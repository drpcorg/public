package specs_test

import (
	"testing"

	"github.com/drpcorg/public"
	specs "github.com/drpcorg/public/pkg/methods"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEmbeddedLocalResults(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	evmStatic := map[string]string{
		"net_peerCount":      `"0x2a"`,
		"net_listening":      `true`,
		"web3_clientVersion": `"Geth/v10.0.0/drpc"`,
		"eth_syncing":        `false`,
		"eth_coinbase":       `"0x0000000000000000000000000000000000000000"`,
		"eth_mining":         `false`,
		"eth_hashrate":       `"0x0"`,
		"eth_accounts":       `[]`,
	}
	evmHandlers := map[string]specs.LocalHandler{
		"eth_chainId": specs.LocalHandlerChainId,
		"net_version": specs.LocalHandlerNetVersion,
		"web3_sha3":   specs.LocalHandlerWeb3Sha3,
		"rpc_modules": specs.LocalHandlerRpcModules,
	}
	for _, spec := range []string{"eth", "tron", "monad", "robinhood", "astar", "cosmos-evm", "hyperliquid", "klaytn"} {
		for name, want := range evmStatic {
			assertLocalResult(t, spec, name, want)
		}
		for name, want := range evmHandlers {
			method := specs.GetSpecMethod(spec, name)
			require.NotNil(t, method, "%s %s", spec, name)
			assert.True(t, method.IsLocal(), "%s %s", spec, name)
			assert.Equal(t, want, method.LocalHandler(), "%s %s", spec, name)
		}
	}

	assertLocalResult(t, "cosmos", "health", `"{}"`)
	assertLocalResult(t, "cosmos-evm", "health", `"{}"`)
	assertLocalResult(t, "polkadot", "system_health", `{"peers":15,"isSyncing":false,"shouldHavePeers":true}`)
	assertLocalResult(t, "avail", "system_health", `{"peers":15,"isSyncing":false,"shouldHavePeers":true}`)
	assertLocalResult(t, "solana", "getHealth", `"ok"`)

	starknetChainId := specs.GetSpecMethod("starknet", "starknet_chainId")
	assert.True(t, starknetChainId.IsLocal())
	assert.Equal(t, specs.LocalHandlerChainId, starknetChainId.LocalHandler())

	unruggable := specs.GetSpecMethod("drpc", "drpc_unruggable")
	assert.True(t, unruggable.IsLocal())
	assert.Equal(t, specs.LocalHandlerUnruggable, unruggable.LocalHandler())
}

// Astar, Celestia and Stellar import or share these names but forward them to the node.
func TestEmbeddedForwardedHealthMethods(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	for _, tc := range []struct{ spec, method string }{
		{"astar", "system_health"},
		{"celestia", "health"},
		{"stellar", "getHealth"},
	} {
		method := specs.GetSpecMethod(tc.spec, tc.method)
		require.NotNil(t, method, "%s %s", tc.spec, tc.method)
		assert.False(t, method.IsLocal(), "%s %s", tc.spec, tc.method)
		_, ok := method.LocalResult()
		assert.False(t, ok, "%s %s", tc.spec, tc.method)
		assert.False(t, method.IsCacheable(), "%s %s keeps the import's cacheable", tc.spec, tc.method)
	}
}

func TestEmbeddedProviderHandlers(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	for _, spec := range []string{"eth", "tron", "cosmos-evm", "hyperliquid"} {
		assert.Equal(t, specs.LocalHandlerProviderHead, specs.GetSpecMethod(spec, "eth_blockNumber").LocalHandler(), spec)
	}
	// Monad and Robinhood answer eth_blockNumber from the node.
	for _, spec := range []string{"monad", "robinhood"} {
		method := specs.GetSpecMethod(spec, "eth_blockNumber")
		assert.Empty(t, method.LocalHandler(), spec)
		assert.True(t, method.ShouldEnforceIntegrity(), spec)
		assert.False(t, method.IsCacheable(), spec)
	}

	firstSlot := specs.GetSpecMethod("solana", "getFirstAvailableBlock")
	assert.Equal(t, specs.LocalHandlerProviderFirstSlot, firstSlot.LocalHandler())
	assert.False(t, firstSlot.IsLocal())
}

// drpc_unruggable reaches chains only through extra-method-specs.
func TestDrpcSpecIsAttachedNotImported(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	refs := methodSpecRefs(t, public.GetChainConfig())
	assert.Contains(t, refs["drpc"], "default settings extra-method-specs")
	for name := range refs {
		if name != "drpc" {
			assert.Nil(t, specs.GetSpecMethod(name, "drpc_unruggable"), name)
		}
	}
}

func assertLocalResult(t *testing.T, spec, name, want string) {
	t.Helper()
	method := specs.GetSpecMethod(spec, name)
	require.NotNil(t, method, "%s %s", spec, name)
	assert.True(t, method.IsLocal(), "%s %s", spec, name)
	result, ok := method.LocalResult()
	assert.True(t, ok, "%s %s", spec, name)
	assert.JSONEq(t, want, string(result), "%s %s", spec, name)
}
