package specs_test

import (
	"slices"
	"strings"
	"testing"

	mapset "github.com/deckarep/golang-set/v2"
	specs "github.com/drpcorg/public/pkg/methods"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTendermintApiConnectorType(t *testing.T) {
	assert.Equal(t, specs.TendermintConnector, specs.GetApiConnectorType("tendermint"))
	assert.Equal(t, "tendermint", specs.TendermintConnector.String())
	assert.NoError(t, specs.ValidateApiConnectorType("tendermint"))
	assert.False(t, specs.IsAdditionalApiConnectorType(specs.TendermintConnector))
	assert.Contains(t, specs.GetPlainApiConnectorType(), specs.TendermintConnector)
}

// The tendermint connector must win over rest when both are configured, so it
// is the one that drives head/health/labels/lower-bound accounting.
func TestTendermintIsPreferredOverRest(t *testing.T) {
	assert.Less(t, specs.TendermintConnector, specs.RestConnector)
	assert.Less(t, specs.JsonRpcConnector, specs.TendermintConnector)
}

func TestCosmosBundleCarriesAllConnectorFamilies(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	assert.ElementsMatch(t,
		[]specs.ApiConnectorType{specs.TendermintConnector, specs.RestConnector, specs.GrpcConnector},
		specs.GetSpecConnectors("cosmos"),
	)

	tendermintOnly := specs.GetSpecMethodsByConnectors("cosmos", []specs.ApiConnectorType{specs.TendermintConnector})
	require.NotNil(t, tendermintOnly)
	tendermintMethods := tendermintOnly[specs.DefaultMethodGroup]
	assert.Contains(t, tendermintMethods, "status")
	assert.Contains(t, tendermintMethods, "GET#/status")
	assert.NotContains(t, tendermintMethods, "GET#/cosmos/bank/v1beta1/params")

	restOnly := specs.GetSpecMethodsByConnectors("cosmos", []specs.ApiConnectorType{specs.RestConnector})
	require.NotNil(t, restOnly)
	restMethods := restOnly[specs.DefaultMethodGroup]
	assert.Contains(t, restMethods, "GET#/cosmos/bank/v1beta1/params")
	assert.NotContains(t, restMethods, "status")

	grpcOnly := specs.GetSpecMethodsByConnectors("cosmos", []specs.ApiConnectorType{specs.GrpcConnector})
	require.NotNil(t, grpcOnly)
	grpcMethods := grpcOnly[specs.DefaultMethodGroup]
	assert.Contains(t, grpcMethods, "/cosmos.bank.v1beta1.Query/Params")
	assert.NotContains(t, grpcMethods, "GET#/cosmos/bank/v1beta1/params")
	assert.NotContains(t, grpcMethods, "status")
}

// Every tendermint method is reachable both as a JSON-RPC name and as a URI
// call, because CometBFT serves both shapes on the same port.
func TestTendermintMethodsAreDeclaredInBothShapes(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	groups := specs.GetSpecMethodsByConnectors("cosmos-tendermint", []specs.ApiConnectorType{specs.TendermintConnector})
	require.NotNil(t, groups)
	methods := groups[specs.DefaultMethodGroup]
	require.NotEmpty(t, methods)

	for name := range methods {
		if strings.HasPrefix(name, "GET#/") {
			assert.Contains(t, methods, strings.TrimPrefix(name, "GET#/"), "json-rpc twin of %s", name)
			continue
		}
		assert.Contains(t, methods, "GET#/"+name, "rest twin of %s", name)
	}
}

func TestCosmosMethodsAreNotCacheable(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	for _, connectorType := range []specs.ApiConnectorType{specs.TendermintConnector, specs.RestConnector, specs.GrpcConnector} {
		groups := specs.GetSpecMethodsByConnectors("cosmos", []specs.ApiConnectorType{connectorType})
		require.NotEmpty(t, groups[specs.DefaultMethodGroup], "methods for %s", connectorType)
		for name, method := range groups[specs.DefaultMethodGroup] {
			assert.False(t, method.IsCacheable(), "%s must not be cacheable", name)
		}
	}
}

// The broadcast group exists so an operator can disable transaction
// submission as a set. Fan-out is deliberately not declared on the tendermint
// side yet, so those methods must carry no dispatch policy.
func TestCosmosBroadcastGroup(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	broadcastGroup := specs.GetSpecMethodsByConnectors("cosmos", nil)["broadcast"]
	assert.Len(t, broadcastGroup, 10)

	for _, name := range []string{
		"broadcast_tx_sync", "broadcast_tx_async", "broadcast_tx_commit", "broadcast_evidence",
		"GET#/broadcast_tx_sync", "GET#/broadcast_tx_async", "GET#/broadcast_tx_commit", "GET#/broadcast_evidence",
		"POST#/cosmos/tx/v1beta1/txs", "/cosmos.tx.v1beta1.Service/BroadcastTx",
	} {
		method := specs.GetSpecMethod("cosmos", name)
		require.NotNil(t, method, name)
		assert.Contains(t, broadcastGroup, name)
		assert.False(t, method.IsBroadcastDispatch(), "%s must not declare a dispatch policy", name)
	}
}

// dump_consensus_state / consensus_state leak validator-level detail, so they
// ship declared-but-disabled (dshackle marks them "not safe").
func TestCosmosUnsafeMethodsAreDisabled(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	for _, name := range []string{
		"dump_consensus_state", "consensus_state",
		"GET#/dump_consensus_state", "GET#/consensus_state",
	} {
		assert.Nil(t, specs.GetSpecMethod("cosmos", name), "%s must not be enabled by default", name)
	}
}

func TestCosmosRestPathMatching(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	cases := []struct {
		path         string
		wantTemplate string
		wantParams   []string
	}{
		// tendermint URI calls sit at the root
		{"GET#/status", "GET#/status", nil},
		{"GET#/block", "GET#/block", nil},
		{"GET#/abci_query", "GET#/abci_query", nil},
		// cosmos LCD routes
		{"GET#/cosmos/base/tendermint/v1beta1/blocks/latest", "GET#/cosmos/base/tendermint/v1beta1/blocks/latest", nil},
		{"GET#/cosmos/base/tendermint/v1beta1/blocks/25000000", "GET#/cosmos/base/tendermint/v1beta1/blocks/*", []string{"25000000"}},
		{"GET#/cosmos/bank/v1beta1/balances/cosmos1abc", "GET#/cosmos/bank/v1beta1/balances/*", []string{"cosmos1abc"}},
		{"GET#/cosmos/bank/v1beta1/balances/cosmos1abc/by_denom", "GET#/cosmos/bank/v1beta1/balances/*/by_denom", []string{"cosmos1abc"}},
		{"GET#/cosmos/staking/v1beta1/validators/cosmosvaloper1x/delegations/cosmos1y/unbonding_delegation", "GET#/cosmos/staking/v1beta1/validators/*/delegations/*/unbonding_delegation", []string{"cosmosvaloper1x", "cosmos1y"}},
		{"POST#/cosmos/tx/v1beta1/txs", "POST#/cosmos/tx/v1beta1/txs", nil},
		{"GET#/cosmos/tx/v1beta1/txs/ABCDEF", "GET#/cosmos/tx/v1beta1/txs/*", []string{"ABCDEF"}},
		{"GET#/cosmos/tx/v1beta1/txs/block/123", "GET#/cosmos/tx/v1beta1/txs/block/*", []string{"123"}},
		// literal segments win over the wildcard sibling
		{"GET#/cosmwasm/wasm/v1/contract/build_address", "GET#/cosmwasm/wasm/v1/contract/build_address", nil},
		{"GET#/cosmwasm/wasm/v1/contract/cosmos1c", "GET#/cosmwasm/wasm/v1/contract/*", []string{"cosmos1c"}},
		{"GET#/cosmwasm/wasm/v1/contract/cosmos1c/smart/eyJhIjoxfQ==", "GET#/cosmwasm/wasm/v1/contract/*/smart/*", []string{"cosmos1c", "eyJhIjoxfQ=="}},
		{"GET#/ibc/core/channel/v1/channels/channel-0/ports/transfer/packet_commitments/7/unreceived_acks", "GET#/ibc/core/channel/v1/channels/*/ports/*/packet_commitments/*/unreceived_acks", []string{"channel-0", "transfer", "7"}},
	}
	for _, c := range cases {
		template, params, ok := specs.MatchRestMethod("cosmos", c.path)
		assert.True(t, ok, "expected %s to match", c.path)
		assert.Equal(t, c.wantTemplate, template, "template for %s", c.path)
		assert.Equal(t, c.wantParams, params, "params for %s", c.path)
	}
}

// Every cosmos gRPC method is unary: the SDK's Query/Service descriptors
// declare no client- or server-streaming RPC, so the spec carries no
// grpc.call-type annotation anywhere and the unary default must hold.
func TestCosmosGrpcMethodsAreUnary(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	groups := specs.GetSpecMethodsByConnectors("cosmos", []specs.ApiConnectorType{specs.GrpcConnector})
	require.NotNil(t, groups)
	methods := groups[specs.DefaultMethodGroup]
	require.NotEmpty(t, methods)

	for name, method := range methods {
		assert.Equal(t, specs.GrpcCallTypeUnary, method.GrpcCallType(), name)
		assert.False(t, method.IsSubscribe(), "%s must not be routed as a subscription", name)
		assert.True(t, strings.HasPrefix(name, "/") && strings.Count(name, "/") == 2,
			"%s must be a full /package.Service/Method name", name)
	}
}

// The gRPC ingress serves reflection from GetGrpcServices, so the cosmos half
// of that list is pinned here. Modules the chains fork (mint - osmosis serves
// osmosis.mint.v1beta1, celestia serves celestia.mint.v1) and modules no
// mainnet enables (nft, group, circuit, epochs) are deliberately absent.
//
// CosmWasm and IBC are not Cosmos SDK modules but every chain in the bundle
// runs them, so they are declared here for parity with cosmos-rest.json. A
// chain that lacks one disables its methods in a per-chain spec, the way
// viction.json disables eth_getProof.
func TestGetGrpcServicesListsAllCosmosServices(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	groups := specs.GetSpecMethodsByConnectors("cosmos", []specs.ApiConnectorType{specs.GrpcConnector})
	require.NotNil(t, groups)

	services := mapset.NewThreadUnsafeSet[string]()
	for name := range groups[specs.DefaultMethodGroup] {
		service, _, found := strings.Cut(strings.TrimPrefix(name, "/"), "/")
		require.True(t, found, name)
		services.Add(service)
	}
	cosmosServices := services.ToSlice()
	slices.Sort(cosmosServices)

	// Every one of these is advertised through GetGrpcServices.
	assert.Subset(t, specs.GetGrpcServices(), cosmosServices)
	assert.Equal(t, []string{
		"cosmos.auth.v1beta1.Query",
		"cosmos.authz.v1beta1.Query",
		"cosmos.bank.v1beta1.Query",
		"cosmos.base.node.v1beta1.Service",
		"cosmos.base.tendermint.v1beta1.Service",
		"cosmos.consensus.v1.Query",
		"cosmos.distribution.v1beta1.Query",
		"cosmos.evidence.v1beta1.Query",
		"cosmos.feegrant.v1beta1.Query",
		"cosmos.gov.v1.Query",
		"cosmos.gov.v1beta1.Query",
		"cosmos.mint.v1beta1.Query",
		"cosmos.params.v1beta1.Query",
		"cosmos.slashing.v1beta1.Query",
		"cosmos.staking.v1beta1.Query",
		"cosmos.tx.v1beta1.Service",
		"cosmos.upgrade.v1beta1.Query",
		"cosmwasm.wasm.v1.Query",
		"ibc.applications.transfer.v1.Query",
		"ibc.core.channel.v1.Query",
		"ibc.core.client.v1.Query",
		"ibc.core.connection.v1.Query",
	}, cosmosServices)
}

// Cosmos SDK chains with an EVM module (Injective and the like) serve the EVM
// JSON-RPC next to the Cosmos endpoints, so the cosmos-evm bundle is the union
// of eth and cosmos. Both halves keep their own behaviour.
func TestCosmosEvmBundleCarriesEthAndCosmos(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	assert.ElementsMatch(t,
		[]specs.ApiConnectorType{
			specs.JsonRpcConnector,
			specs.WebsocketConnector,
			specs.TendermintConnector,
			specs.RestConnector,
			specs.GrpcConnector,
		},
		specs.GetSpecConnectors("cosmos-evm"),
	)

	ethMethod := specs.GetSpecMethod("cosmos-evm", "eth_getBalance")
	require.NotNil(t, ethMethod)
	assert.True(t, ethMethod.IsCacheable())

	tendermintMethod := specs.GetSpecMethod("cosmos-evm", "status")
	require.NotNil(t, tendermintMethod)
	assert.False(t, tendermintMethod.IsCacheable())

	assert.NotNil(t, specs.GetSpecMethod("cosmos-evm", "GET#/cosmos/bank/v1beta1/params"))
	assert.NotNil(t, specs.GetSpecMethod("cosmos-evm", "/cosmos.bank.v1beta1.Query/Params"))

	jsonRPCOnly := specs.GetSpecMethodsByConnectors("cosmos-evm", []specs.ApiConnectorType{specs.JsonRpcConnector})
	require.NotNil(t, jsonRPCOnly)
	assert.Contains(t, jsonRPCOnly[specs.DefaultMethodGroup], "eth_getBalance")
	assert.NotContains(t, jsonRPCOnly[specs.DefaultMethodGroup], "status")

	tendermintOnly := specs.GetSpecMethodsByConnectors("cosmos-evm", []specs.ApiConnectorType{specs.TendermintConnector})
	require.NotNil(t, tendermintOnly)
	assert.Contains(t, tendermintOnly[specs.DefaultMethodGroup], "status")
	assert.NotContains(t, tendermintOnly[specs.DefaultMethodGroup], "eth_getBalance")
}

// Celestia is a Cosmos SDK chain whose DA node also serves its own JSON-RPC
// (header.*, blob.*, share.*) and websocket subscriptions, so the celestia
// bundle is the union of celestia-json-rpc, celestia-websocket and cosmos.
func TestCelestiaBundleCarriesDaRpcAndCosmos(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	assert.ElementsMatch(t,
		[]specs.ApiConnectorType{
			specs.JsonRpcConnector,
			specs.WebsocketConnector,
			specs.TendermintConnector,
			specs.RestConnector,
			specs.GrpcConnector,
		},
		specs.GetSpecConnectors("celestia"),
	)

	daMethod := specs.GetSpecMethod("celestia", "header.GetByHeight")
	require.NotNil(t, daMethod)
	assert.False(t, daMethod.IsCacheable())

	assert.NotNil(t, specs.GetSpecMethod("celestia", "status"))
	assert.NotNil(t, specs.GetSpecMethod("celestia", "GET#/cosmos/bank/v1beta1/params"))
	assert.NotNil(t, specs.GetSpecMethod("celestia", "/cosmos.bank.v1beta1.Query/Params"))

	jsonRPCOnly := specs.GetSpecMethodsByConnectors("celestia", []specs.ApiConnectorType{specs.JsonRpcConnector})
	require.NotNil(t, jsonRPCOnly)
	assert.Contains(t, jsonRPCOnly[specs.DefaultMethodGroup], "header.GetByHeight")
	assert.NotContains(t, jsonRPCOnly[specs.DefaultMethodGroup], "status")
}
