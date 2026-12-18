package specs_test

import (
	"maps"
	"slices"
	"testing"

	specs "github.com/drpcorg/public/pkg/methods"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dproxy reads router, workload and the routing-class tags by method name
// across all specs; chain-specific tags it reads from the chain's spec.
func TestRoutingSettingsByName(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	routers := map[string]specs.Router{}
	workloads := map[string]specs.Workload{}
	tagged := map[specs.MethodTag]map[string]bool{}
	for _, spec := range shippedSpecNames(t) {
		for name, method := range specs.GetSpecMethodsByConnectors(spec, nil)[specs.DefaultMethodGroup] {
			if r := method.Router(); r != "" {
				if previous, ok := routers[name]; ok {
					assert.Equal(t, previous, r, "%s router in %s", name, spec)
				}
				routers[name] = r
			}
			if w := method.Workload(); w != "" {
				if previous, ok := workloads[name]; ok {
					assert.Equal(t, previous, w, "%s workload in %s", name, spec)
				}
				workloads[name] = w
			}
			for _, tag := range method.Tags() {
				if tagged[tag] == nil {
					tagged[tag] = map[string]bool{}
				}
				tagged[tag][name] = true
			}
		}
	}

	assert.Equal(t, map[string]specs.Router{
		"eth_getLogs":              specs.RouterLogs,
		"eth_call":                 specs.RouterCall,
		"eth_createAccessList":     specs.RouterCall,
		"eth_estimateGas":          specs.RouterCall,
		"eth_getTransactionByHash": specs.RouterTransactionByHash,
	}, routers)
	assert.Equal(t, map[string]specs.Workload{
		"eth_call":                  specs.WorkloadCall,
		"eth_estimateGas":           specs.WorkloadCall,
		"eth_getLogs":               specs.WorkloadLogs,
		"eth_getTransactionReceipt": specs.WorkloadHeavy,
		"eth_sendRawTransaction":    specs.WorkloadHeavy,
		"eth_getBlockByNumber":      specs.WorkloadHeavy,
		"eth_getTransactionByHash":  specs.WorkloadHeavy,
		"eth_getTransactionCount":   specs.WorkloadHeavy,
		"eth_getBlockByHash":        specs.WorkloadHeavy,
		"eth_getFilterChanges":      specs.WorkloadFilter,
		"eth_getFilterLogs":         specs.WorkloadFilter,
		"eth_newFilter":             specs.WorkloadFilter,
		// a status call, not a debug trace: no debug rating or plan gate
		"debug_proofsSyncStatus": specs.WorkloadCommon,
	}, workloads)

	names := func(tag specs.MethodTag) []string { return slices.Sorted(maps.Keys(tagged[tag])) }
	assert.Equal(t, []string{"eth_sendBundle", "eth_sendRawTransaction", "sendTransaction"}, names(specs.TagWrite))
	assert.Equal(t, []string{"eth_sendBundle"}, names(specs.TagBundle))
	assert.Equal(t, []string{"getBalance", "getHealth", "getLatestBlockhash", "getSlot"}, names(specs.TagVolatile))
	assert.Equal(t, []string{"eth_getProof", "linea_getProof"}, names(specs.TagProviderSwitch))
	assert.Equal(t, []string{"eth_getTransactionByHash", "eth_getTransactionReceipt"}, names(specs.TagTxLookup))
	assert.Equal(t, []string{
		"debug_traceBlock", "debug_traceBlockByHash", "debug_traceBlockByNumber", "debug_traceCall", "debug_traceTransaction",
		"eth_getBlockByHash", "eth_getBlockByNumber", "eth_getTransactionByHash", "eth_getTransactionReceipt",
	}, names(specs.TagValidateParams))
}

func TestChainRoutingTags(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	tagged := func(spec string, tag specs.MethodTag) []string {
		var out []string
		for name, method := range specs.GetSpecMethodsByConnectors(spec, nil)[specs.DefaultMethodGroup] {
			if method.HasTag(tag) {
				out = append(out, name)
			}
		}
		slices.Sort(out)
		return out
	}
	flashblocks := []string{"eth_getBalance", "eth_getBlockByNumber", "eth_getTransactionCount", "eth_sendRawTransaction", "eth_simulateV1"}
	for _, spec := range []string{"base", "base-mainnet"} {
		assert.Equal(t, flashblocks, tagged(spec, specs.TagFlashblocks), spec)
	}
	assert.Empty(t, tagged("base", specs.TagArchiveOnly))
	assert.Empty(t, tagged("base", specs.TagArchiveHistorical))
	assert.Equal(t, []string{"eth_getBlockByHash", "eth_getTransactionByBlockHashAndIndex", "eth_getTransactionByHash"},
		tagged("base-mainnet", specs.TagArchiveOnly))
	assert.Equal(t, []string{"eth_getBlockByNumber", "eth_getTransactionByBlockNumberAndIndex"},
		tagged("base-mainnet", specs.TagArchiveHistorical))

	// hl-node and reth differ on these: system transactions (measured on
	// nanoreth --hl-node-compliant-multiplexed, block 52116201)
	assert.Equal(t, []string{
		"debug_traceTransaction", "eth_blockNumber", "eth_feeHistory", "eth_getBlockByHash", "eth_getBlockByNumber",
		"eth_getBlockReceipts", "eth_getBlockTransactionCountByHash", "eth_getBlockTransactionCountByNumber", "eth_getLogs",
		"eth_getTransactionByBlockHashAndIndex", "eth_getTransactionByBlockNumberAndIndex", "eth_getTransactionByHash",
		"eth_getTransactionReceipt", "eth_newFilter",
	}, tagged("hyperliquid", specs.TagNativeTxDiff))
	assert.Equal(t, []string{"eth_getRawTransactionByBlockHashAndIndex", "eth_getRawTransactionByBlockNumberAndIndex"},
		tagged("hyperliquid-eth-extra", specs.TagNativeTxDiff))
	assert.Equal(t, []string{
		"eth_call", "eth_createAccessList", "eth_estimateGas", "eth_getBalance", "eth_getCode", "eth_getStorageAt", "eth_getTransactionCount",
	}, tagged("hyperliquid", specs.TagHeadOnly))
	for _, tag := range []specs.MethodTag{specs.TagNativeTxDiff, specs.TagHeadOnly, specs.TagFlashblocks, specs.TagArchiveOnly, specs.TagArchiveHistorical} {
		assert.Empty(t, tagged("eth", tag), tag)
	}

	// a chain spec that sets tags keeps the inherited ones it still needs
	for _, spec := range []string{"base-mainnet", "hyperliquid"} {
		for _, name := range []string{"eth_getBlockByNumber", "eth_getBlockByHash", "eth_getTransactionByHash"} {
			assert.True(t, specs.GetSpecMethod(spec, name).HasTag(specs.TagValidateParams), "%s %s", spec, name)
		}
		assert.True(t, specs.GetSpecMethod(spec, "eth_getTransactionByHash").HasTag(specs.TagTxLookup), spec)
	}
	assert.True(t, specs.GetSpecMethod("base", "eth_sendRawTransaction").HasTag(specs.TagWrite))
}

func TestProviderExtensionsStayOutsideNodecoreBundles(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())
	for bundle, count := range map[string]int{"algorand": 7, "solana": 2} {
		extra := specs.GetSpecMethodsByConnectors(bundle+"-extra", nil)[specs.DefaultMethodGroup]
		require.Len(t, extra, count, bundle)
		for name, method := range extra {
			assert.Nil(t, specs.GetSpecMethod(bundle, name), name)
			_, ok := method.Bound()
			assert.True(t, ok, name)
		}
	}
}
