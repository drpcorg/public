package specs_test

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/drpcorg/public/pkg/methods"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadInheritanceSpecs(t *testing.T) {
	t.Helper()
	require.NoError(t, specs.NewMethodSpecLoaderWithFs(os.DirFS("test_specs/inheritance")).Load())
}

func TestRedeclaredMethodInheritsEverySetting(t *testing.T) {
	loadInheritanceSpecs(t)
	ctx := context.Background()

	for _, specName := range []string{"child", "bundle"} {
		t.Run(specName, func(t *testing.T) {
			parsed := specs.GetSpecMethod(specName, "parsed")
			require.NotNil(t, parsed)
			assert.Equal(t, "trace", parsed.Group)
			assert.False(t, parsed.IsCacheable())
			assert.True(t, parsed.ShouldEnforceIntegrity())
			assert.True(t, parsed.IsNotNullDispatch())
			assert.Equal(t, &specs.BlockNumberParam{BlockNumber: rpc.BlockNumber(16)}, parsed.Parse(ctx, []any{"0x0", "0x10"}))

			assert.True(t, specs.GetSpecMethod(specName, "local_method").IsLocal())
			assert.True(t, specs.GetSpecMethod(specName, "create_filter").IsStickyCreate())

			useFilter := specs.GetSpecMethod(specName, "use_filter")
			assert.True(t, useFilter.IsStickySend())
			assert.Equal(t, &specs.StringParam{Value: "0xabc"}, useFilter.Parse(ctx, []any{"0xabc"}))
			assert.Equal(t, `["0xdef"]`, string(useFilter.Modify(ctx, []any{"0xabc"}, "0xdef")))

			subscribe := specs.GetSpecMethod(specName, "subscribe")
			assert.True(t, subscribe.IsSubscribe())
			unsubscribe, ok := specs.GetUnsubscribeMethod(specName, "subscribe")
			assert.True(t, ok)
			assert.Equal(t, "unsubscribe", unsubscribe)
			assert.True(t, specs.GetSubMethods(specName).Contains("subscribe"))
		})
	}
}

func TestRedeclaredMethodKeepsInheritedGroupInEveryView(t *testing.T) {
	loadInheritanceSpecs(t)

	views := map[string][]specs.ApiConnectorType{
		"all":       nil,
		"json-rpc":  {specs.JsonRpcConnector},
		"websocket": {specs.WebsocketConnector},
	}
	for name, connectors := range views {
		t.Run(name, func(t *testing.T) {
			groups := specs.GetSpecMethodsByConnectors("child", connectors)
			require.Contains(t, groups["trace"], "parsed")
			assert.NotContains(t, groups["common"], "parsed")
			assert.False(t, groups["trace"]["parsed"].IsCacheable())
			assert.Contains(t, groups["filter"], "create_filter")
			assert.Contains(t, groups["filter"], "use_filter")
			assert.Contains(t, groups[specs.SubMethodGroup], "subscribe")
		})
	}
}

func TestRedeclaredMethodInheritsThroughSeveralLevels(t *testing.T) {
	loadInheritanceSpecs(t)
	ctx := context.Background()

	parsed := specs.GetSpecMethod("grandchild", "parsed")
	require.NotNil(t, parsed)
	assert.True(t, parsed.IsCacheable())
	assert.Equal(t, "trace", parsed.Group)
	assert.True(t, parsed.ShouldEnforceIntegrity())
	assert.True(t, parsed.IsNotNullDispatch())
	assert.NotNil(t, parsed.Parse(ctx, []any{"0x0", "latest"}))
	assert.True(t, specs.GetSpecMethod("grandchild", "use_filter").IsStickySend())
}

func TestRedeclaredMethodOverridesWithPresentValues(t *testing.T) {
	loadInheritanceSpecs(t)
	ctx := context.Background()

	parsed := specs.GetSpecMethod("override", "parsed")
	require.NotNil(t, parsed)
	assert.True(t, parsed.IsCacheable())
	assert.False(t, parsed.ShouldEnforceIntegrity())
	assert.Equal(t, specs.DispatchDefault, parsed.DispatchPolicy())
	assert.Nil(t, parsed.Parse(ctx, []any{"0x0", "0x10"}), "tag-parser: null clears the inherited parser")

	groups := specs.GetSpecMethodsByConnectors("override", nil)
	assert.Contains(t, groups["common"], "parsed")
	assert.NotContains(t, groups["trace"], "parsed")

	assert.False(t, specs.GetSpecMethod("override", "local_method").IsLocal())
	assert.False(t, specs.GetSpecMethod("override", "create_filter").IsStickyCreate())
	assert.False(t, specs.GetSpecMethod("override", "subscribe").IsSubscribe())
	assert.False(t, specs.GetSubMethods("override").Contains("subscribe"))

	// The parent is untouched by its importers.
	assert.False(t, specs.GetSpecMethod("parent", "parsed").IsCacheable())
	assert.True(t, specs.GetSpecMethod("parent", "local_method").IsLocal())
}

func TestDisabledRedeclarationRemovesMethodFromEveryGroup(t *testing.T) {
	loadInheritanceSpecs(t)

	assert.Nil(t, specs.GetSpecMethod("override", "plain_method"))
	for group, methods := range specs.GetSpecMethodsByConnectors("override", nil) {
		assert.NotContains(t, methods, "plain_method", group)
	}
	for group, methods := range specs.GetSpecMethodsByConnectors("override", []specs.ApiConnectorType{specs.JsonRpcConnector}) {
		assert.NotContains(t, methods, "plain_method", group)
	}
}

func TestRedeclaredGrpcMethodInheritsCallTypeButNotDefaults(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoaderWithFs(os.DirFS("test_specs/inheritance_grpc")).Load())

	stream := specs.GetSpecMethod("child", "/pkg.Service/Stream")
	assert.Equal(t, specs.GrpcCallTypeServerStreamFinite, stream.GrpcCallType())
	assert.False(t, stream.IsCacheable())
	assert.True(t, stream.IsSubscribe())

	unary := specs.GetSpecMethod("child", "/pkg.Service/Unary")
	assert.Equal(t, specs.GrpcCallTypeServerStreamSubscription, unary.GrpcCallType())
	assert.False(t, unary.IsCacheable())

	// The parent's cacheable default is not a declaration, so it is not inherited.
	plain := specs.GetSpecMethod("child", "/pkg.Service/Plain")
	assert.Equal(t, specs.GrpcCallTypeServerStreamSubscription, plain.GrpcCallType())
	assert.False(t, plain.IsCacheable())
	assert.True(t, specs.GetSpecMethod("parent", "/pkg.Service/Plain").IsCacheable())
}

func TestRedeclarationIsValidatedWithInheritedSettings(t *testing.T) {
	err := specs.NewMethodSpecLoaderWithFs(os.DirFS("test_specs/inheritance_conflict")).Load()
	assert.ErrorContains(t, err, "couldn't merge method specs: spec 'child', error 'method 'local_method': dispatch cannot be used with local methods'")
}

// The shipped re-declarations only disable methods: the methods they keep must
// stay identical to the imported ones.
func TestShippedRedeclarationsBehaveAsBefore(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	disabled := map[string][]string{
		"arbitrum": {
			"trace_call", "trace_callMany", "trace_rawTransaction", "trace_replayBlockTransactions",
			"trace_replayTransaction", "trace_block", "trace_filter", "trace_get", "trace_transaction",
		},
		"hyperliquid-eth": {"eth_getProof"},
		"viction":         {"eth_getProof"},
		"zksync":          {"eth_maxPriorityFeePerGas"},
	}
	eth := specs.GetSpecMethodsByConnectors("eth", nil)
	for specName, removed := range disabled {
		t.Run(specName, func(t *testing.T) {
			groups := specs.GetSpecMethodsByConnectors(specName, nil)
			for _, name := range removed {
				assert.Nil(t, specs.GetSpecMethod(specName, name))
				for group, methods := range groups {
					assert.NotContains(t, methods, name, group)
				}
			}
			for group, methods := range eth {
				for name, ethMethod := range methods {
					if _, ok := groups[group][name]; !ok {
						assert.Contains(t, removed, name, "%s/%s", group, name)
						continue
					}
					assert.Equal(t, methodFingerprint(ethMethod), methodFingerprint(groups[group][name]), "%s/%s", group, name)
				}
			}
		})
	}
}

func methodFingerprint(m *specs.Method) string {
	ctx := context.Background()
	fingerprint := fmt.Sprintf("%s|%s|%v|%v|%v|%v|%s|%v|%v|%v|%s|%+v",
		m.Name, m.Group, m.IsCacheable(), m.ShouldEnforceIntegrity(), m.Enabled(), m.IsLocal(), m.DispatchPolicy(),
		m.IsStickySend(), m.IsStickyCreate(), m.IsSubscribe(), m.GrpcCallType(), m.Subscription)
	inputs := []any{
		[]any{"latest", "latest", "latest", "latest"},
		[]any{"0x10", "0x11", "0x12", "0x13"},
		[]any{map[string]any{"fromBlock": "0x1", "toBlock": "0x2"}, map[string]any{"blockNumber": "0x5"}},
		[]any{map[string]any{"blockHash": "0x1111111111111111111111111111111111111111111111111111111111111111"}},
	}
	for _, input := range inputs {
		fingerprint += "|" + paramString(m.Parse(ctx, input))
	}
	return fingerprint
}

func paramString(param specs.MethodParam) string {
	switch p := param.(type) {
	case *specs.BlockRangeParam:
		return fmt.Sprintf("range %v %v", lo.FromPtr(p.From), lo.FromPtr(p.To))
	case nil:
		return "nil"
	default:
		return fmt.Sprintf("%+v", p)
	}
}
