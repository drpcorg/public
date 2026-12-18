package specs_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drpcorg/public"
	"github.com/drpcorg/public/pkg/methods"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

// shippedSpecNames lists the name of every spec file in specs/.
func shippedSpecNames(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("specs/*.json")
	require.NoError(t, err)
	names := make([]string, 0, len(files))
	for _, file := range files {
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		var header struct {
			Spec struct {
				Name string `json:"name"`
			} `json:"spec"`
		}
		require.NoError(t, json.Unmarshal(data, &header), file)
		names = append(names, header.Spec.Name)
	}
	require.NotEmpty(t, names)
	return names
}

// Websocket subscriptions dRPC serves itself reach chains only through
// extra-method-specs, so nodecore never advertises them to its clients.
func TestWebsocketExtensionsAreAttachedNotImported(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	extensions := map[string][3]string{
		"hyperliquid-websocket":     {"hl_subscribe", "hl_subscription", "hl_unsubscribe"},
		"polkadot-legacy-websocket": {"transaction_unstable_submitAndWatch", "transaction_unstable_watch", "transaction_unstable_unwatch"},
	}
	for spec, want := range extensions {
		assert.Equal(t, []specs.ApiConnectorType{specs.WebsocketConnector}, specs.GetSpecConnectors(spec), spec)
		method := specs.GetSpecMethod(spec, want[0])
		require.NotNil(t, method, spec)
		require.NotNil(t, method.Subscription, spec)
		assert.Equal(t, specs.Subscription{IsSubscribe: true, Type: specs.SubscriptionTypeBase, Method: want[1], UnsubMethod: want[2]}, *method.Subscription, spec)
		for _, other := range shippedSpecNames(t) {
			if other != spec {
				assert.Nil(t, specs.GetSpecMethod(other, want[0]), "%s must not import %s", other, spec)
			}
		}
	}
}

func TestExtensionSpecsChainScope(t *testing.T) {
	var chains struct {
		ChainSettings struct {
			Default   chainSpecRefs `yaml:"default"`
			Protocols []struct {
				ID       string        `yaml:"id"`
				Type     string        `yaml:"type"`
				Settings chainSpecRefs `yaml:"settings"`
				Chains   []struct {
					chainSpecRefs `yaml:",inline"`
					Settings      chainSpecRefs `yaml:"settings"`
				} `yaml:"chains"`
			} `yaml:"protocols"`
		} `yaml:"chain-settings"`
	}
	require.NoError(t, yaml.Unmarshal(public.GetChainConfig(), &chains))

	for _, protocol := range chains.ChainSettings.Protocols {
		want := map[string][]string{
			"algorand":    {"eth-extra", "algorand-extra"},
			"solana":      {"eth-extra", "solana-extra"},
			"tron":        {"eth-websocket"},
			"hyperliquid": {"hyperliquid-websocket", "hyperliquid-eth-extra"},
			"astar":       {"polkadot-legacy-websocket"},
		}[protocol.ID]
		if protocol.Type == "polkadot" {
			want = []string{"polkadot-legacy-websocket"}
		}
		extra := protocol.Settings.ExtraMethodSpecs
		if want == nil {
			assert.Nil(t, extra, protocol.ID)
		} else {
			// A protocol list replaces the default one, so it repeats drpc.
			assert.Equal(t, append([]string{"drpc"}, want...), extra, protocol.ID)
		}
		for _, chain := range protocol.Chains {
			assert.Nil(t, chain.ExtraMethodSpecs, protocol.ID)
			assert.Nil(t, chain.Settings.ExtraMethodSpecs, protocol.ID)
		}
	}
}

// dproxy indexes subscribe methods by name across all specs.
func TestSameNamedSubscriptionsAgree(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	seen := map[string]specs.Subscription{}
	where := map[string]string{}
	for _, spec := range shippedSpecNames(t) {
		for name, method := range specs.GetSpecMethodsByConnectors(spec, nil)[specs.SubMethodGroup] {
			if method.Subscription == nil {
				continue
			}
			if previous, ok := seen[name]; ok {
				assert.Equal(t, previous, *method.Subscription, "%s in %s and %s", name, where[name], spec)
				continue
			}
			seen[name] = *method.Subscription
			where[name] = spec
		}
	}
	require.Contains(t, seen, "eth_subscribe")
}

func TestSubscriptionTopicsAndIdFormat(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	for _, spec := range []string{"eth", "klaytn", "astar", "hyperliquid", "eth-websocket"} {
		method := specs.GetSpecMethod(spec, "eth_subscribe")
		require.NotNil(t, method, spec)
		assert.Equal(t, []string{"newHeads", "logs", "newPendingTransactions", "drpc_pendingTransactions"}, method.Subscription.Topics(), spec)
		assert.Empty(t, method.Subscription.IDFormat, spec)
	}

	solana := specs.GetSpecMethodsByConnectors("solana", nil)[specs.SubMethodGroup]
	require.Len(t, solana, 6)
	for name, method := range solana {
		assert.Equal(t, specs.SubscriptionIDFormatNumber, method.Subscription.IDFormat, name)
		assert.True(t, strings.HasSuffix(name, "Subscribe"), name)
	}
	for _, spec := range []string{"polkadot", "celestia", "hyperliquid-websocket", "polkadot-legacy-websocket"} {
		for name, method := range specs.GetSpecMethodsByConnectors(spec, nil)[specs.SubMethodGroup] {
			assert.Empty(t, method.Subscription.IDFormat, "%s %s", spec, name)
			assert.Empty(t, method.Subscription.Topics(), "%s %s", spec, name)
		}
	}
}
