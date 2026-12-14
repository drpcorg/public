package specs_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"testing/fstest"

	"github.com/drpcorg/public/pkg/methods"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadExtensionSpecs(t *testing.T) {
	t.Helper()
	require.NoError(t, specs.NewMethodSpecLoaderWithFs(os.DirFS("test_specs/extensions")).Load())
}

func raw(s string) json.RawMessage {
	return json.RawMessage(s)
}

func TestExtensionSettingsAccessors(t *testing.T) {
	loadExtensionSpecs(t)

	logs := specs.GetSpecMethod("ext", "eth_getLogs")
	bound, ok := logs.Bound()
	assert.True(t, ok)
	assert.Equal(t, specs.Bound{Type: specs.BoundTypeLogs, Require: specs.BoundRequireRange}, bound)
	emptyResult, ok := logs.EmptyResult()
	assert.True(t, ok)
	assert.Equal(t, specs.EmptyResult{Values: []json.RawMessage{raw(`[]`), raw(`null`)}, Uncertain: true}, emptyResult)
	missingBlock, ok := logs.MissingBlock()
	assert.True(t, ok)
	assert.Equal(t, specs.MissingBlockKindError, missingBlock.Kind())
	assert.Equal(t, &specs.MissingBlockError{Code: -32602, Message: "block range extends beyond current head block"}, missingBlock.Error)
	assert.False(t, missingBlock.AnyHeight)
	assert.Equal(t, specs.RouterLogs, logs.Router())
	assert.Equal(t, specs.WorkloadLogs, logs.Workload())
	assert.True(t, logs.HasRequestFix(specs.RequestFixClampLogsToHead))
	assert.False(t, logs.HasRequestFix(specs.RequestFixInputToData))
	assert.Equal(t, ".[0].blockNumber", logs.ResultBlockField())
	stream, ok := logs.StreamResponse()
	assert.True(t, ok)
	assert.True(t, stream)
	assert.Equal(t, []specs.MethodTag{specs.TagValidateParams}, logs.Tags())

	call := specs.GetSpecMethod("ext", "eth_call")
	bound, _ = call.Bound()
	assert.Equal(t, specs.BoundRequireHeight, bound.Require, "an absent require reads as height")
	assert.Equal(t, specs.Fixes{Request: []specs.RequestFix{specs.RequestFixDefaultBlockTag, specs.RequestFixInputToData}}, call.Fixes())
	assert.True(t, call.HasTag(specs.TagHeadOnly))
	assert.False(t, call.HasTag(specs.TagWrite))
	index, ok := call.TagParserArgIndex()
	assert.True(t, ok)
	assert.Equal(t, 1, index)
	assert.Equal(t, specs.BlockRefType, call.TagParserType())
	_, ok = call.StreamResponse()
	assert.False(t, ok)
	emptyResult, _ = call.EmptyResult()
	assert.Equal(t, []json.RawMessage{raw(`null`), raw(`"0x"`)}, emptyResult.Values, "spec defaults apply to methods that do not set the key")
	missingBlock, _ = call.MissingBlock()
	assert.Equal(t, &specs.MissingBlockError{Code: -32000, Message: "header not found"}, missingBlock.Error)

	block := specs.GetSpecMethod("ext", "eth_getBlockByNumber")
	missingBlock, _ = block.MissingBlock()
	assert.Equal(t, specs.MissingBlockKindResult, missingBlock.Kind())
	assert.Equal(t, raw(`null`), missingBlock.Result)
	assert.True(t, missingBlock.AnyHeight)
	emptyResult, _ = block.EmptyResult()
	assert.Equal(t, specs.EmptyResultCheckPrunedBlockBody, emptyResult.Check)
	assert.Empty(t, emptyResult.Values)

	for name, expected := range map[string]string{
		"net_peerCount": `"0x2a"`,
		"eth_accounts":  `[]`,
		"system_health": `{"peers":15,"isSyncing":false}`,
	} {
		method := specs.GetSpecMethod("ext", name)
		assert.True(t, method.IsLocal(), name)
		result, ok := method.LocalResult()
		assert.True(t, ok, name)
		assert.Equal(t, raw(expected), result, name)
	}
	_, ok = call.LocalResult()
	assert.False(t, ok)

	blockNumber := specs.GetSpecMethod("ext", "eth_blockNumber")
	assert.Equal(t, specs.LocalHandlerProviderHead, blockNumber.LocalHandler())
	assert.False(t, blockNumber.IsLocal(), "a local handler does not make the method local")
	bound, _ = blockNumber.Bound()
	assert.Equal(t, specs.BoundRequireHead, bound.Require)

	balance := specs.GetSpecMethod("ext", "getBalance")
	assert.Equal(t, specs.DecoderType, balance.TagParserType())
	assert.Equal(t, "solana-configuration", balance.TagDecoder())
	assert.Equal(t, ".[1]", balance.TagParserPath())
	assert.Nil(t, balance.Parse(context.Background(), []any{"addr", map[string]any{"minContextSlot": 5}}), "decoders run in the consumer")
	assert.True(t, balance.HasTag(specs.TagVolatile))

	missingBlock, _ = specs.GetSpecMethod("ext", "query").MissingBlock()
	assert.Equal(t, specs.MissingBlockKindHandler, missingBlock.Kind())
	assert.Equal(t, specs.MissingBlockHandlerNear, missingBlock.Handler)

	receipts := specs.GetSpecMethod("ext", "eth_getBlockReceipts")
	_, ok = receipts.MissingBlock()
	assert.False(t, ok, "null clears a spec default")
	bound, _ = receipts.Bound()
	assert.Equal(t, specs.Bound{Type: specs.BoundTypeNone}, bound)

	bundle := specs.GetSpecMethod("ext", "eth_sendBundle")
	assert.Equal(t, []specs.MethodTag{specs.TagWrite, specs.TagBundle}, bundle.Tags())
	stream, ok = bundle.StreamResponse()
	assert.True(t, ok)
	assert.False(t, stream)
	emptyResult, _ = bundle.EmptyResult()
	assert.Equal(t, raw(`[]`), emptyResult.NullAs)

	assert.True(t, specs.GetSpecMethod("ext", "node_getBlock").HasResponseFix(specs.ResponseFixNeitherResultNorErrorAsNull))
	assert.True(t, specs.GetSpecMethod("ext", "eth_estimateGas").HasRequestFix(specs.RequestFixParseParams))
}

func TestExtensionSettingsOnRestAndWebsocketSpecs(t *testing.T) {
	loadExtensionSpecs(t)

	beacon := specs.GetSpecMethod("ext-rest", "GET#/eth/v2/beacon/blocks/*")
	assert.Equal(t, "block", beacon.TagDecoder())
	assert.Empty(t, beacon.TagParserPath())
	bound, _ := beacon.Bound()
	assert.True(t, bound.WithBody)
	missingBlock, ok := beacon.MissingBlock()
	assert.True(t, ok)
	assert.Equal(t, specs.MissingBlockKindBody, missingBlock.Kind())
	assert.Equal(t, 404, missingBlock.HTTPStatus)
	assert.Equal(t, raw(`{"code":404,"message":"NOT_FOUND: beacon block"}`), missingBlock.Body)

	tron, _ := specs.GetSpecMethod("ext-rest", "POST#/wallet/gettransactioncountbyblocknum").MissingBlock()
	assert.Equal(t, raw(`{"count":0}`), tron.Body)
	assert.Zero(t, tron.HTTPStatus)

	// ext-ws is imported by no spec and still loads, ready to be attached by name.
	subscribe := specs.GetSpecMethod("ext-ws", "eth_subscribe")
	require.NotNil(t, subscribe)
	assert.Equal(t, []string{"newHeads", "logs"}, subscribe.Subscription.Topics())
	assert.Equal(t, specs.SubscriptionIDFormatNumber, subscribe.Subscription.IDFormat)
	assert.True(t, specs.GetSubMethods("ext-ws").Contains("eth_subscribe"))
}

func TestExtensionSettingsInheritAndOverride(t *testing.T) {
	loadExtensionSpecs(t)

	logs := specs.GetSpecMethod("ext-chain", "eth_getLogs")
	bound, _ := logs.Bound()
	assert.Equal(t, specs.Bound{Type: specs.BoundTypeState, Require: specs.BoundRequireHeight}, bound, "a present object replaces the inherited one")
	assert.Empty(t, logs.Tags(), "[] clears inherited tags")
	emptyResult, _ := logs.EmptyResult()
	assert.True(t, emptyResult.Uncertain)
	assert.Equal(t, specs.RouterLogs, logs.Router())
	assert.True(t, logs.HasRequestFix(specs.RequestFixClampLogsToHead))
	assert.Equal(t, ".[0].blockNumber", logs.ResultBlockField())
	missingBlock, _ := logs.MissingBlock()
	assert.Equal(t, -32602, missingBlock.Error.Code)

	call := specs.GetSpecMethod("ext-chain", "eth_call")
	assert.Equal(t, []specs.MethodTag{specs.TagArchiveOnly}, call.Tags(), "a present list replaces the inherited one")
	assert.Empty(t, call.Fixes().Request)
	assert.Equal(t, specs.RouterCall, call.Router())
	assert.Equal(t, specs.BlockRefType, call.TagParserType())

	assert.Empty(t, specs.GetSpecMethod("ext-chain", "eth_blockNumber").LocalHandler())
	blockBound, _ := specs.GetSpecMethod("ext-chain", "eth_blockNumber").Bound()
	assert.Equal(t, specs.BoundRequireHead, blockBound.Require)

	peerCount := specs.GetSpecMethod("ext-chain", "net_peerCount")
	assert.False(t, peerCount.IsLocal())
	_, ok := peerCount.LocalResult()
	assert.False(t, ok)

	accounts := specs.GetSpecMethod("ext-chain", "eth_accounts")
	assert.True(t, accounts.IsLocal())
	result, _ := accounts.LocalResult()
	assert.Equal(t, raw(`["0x1"]`), result)
}

func TestExtensionSettingsValidation(t *testing.T) {
	plain := func(settings string) string {
		return `{"spec": {"name": "test", "api-connectors": ["json-rpc"], "type": "plain"},
			"methods": [{"name": "m", "settings": ` + settings + `}]}`
	}
	withParser := func(parser, settings string) string {
		return `{"spec": {"name": "test", "api-connectors": ["json-rpc"], "type": "plain"},
			"methods": [{"name": "m", "tag-parser": ` + parser + `, "settings": ` + settings + `}]}`
	}
	tests := []struct {
		name        string
		spec        string
		expectedErr string
	}{
		{"bound without type", plain(`{"bound": {"require": "head"}}`), "bound.type is required"},
		{"bound unknown type", plain(`{"bound": {"type": "storage"}}`), "unknown bound.type - storage"},
		{"bound unknown require", plain(`{"bound": {"type": "block", "require": "archive"}}`), "unknown bound.require - archive"},
		{"bound none with require", plain(`{"bound": {"type": "none", "require": "head"}}`), "bound.type 'none' takes no require or with-body"},
		{"empty-result without content", plain(`{"empty-result": {}}`), "empty-result needs values, check or null-as"},
		{"empty-result unknown check", plain(`{"empty-result": {"check": "starknet-events"}}`), "unknown empty-result.check - starknet-events"},
		{"empty-result uncertain alone", plain(`{"empty-result": {"uncertain": true, "null-as": []}}`), "empty-result.uncertain needs values or check"},
		{"empty-result null-as null", plain(`{"empty-result": {"values": [null], "null-as": null}}`), "empty-result.null-as must be a non-null JSON value"},
		{"missing-block two kinds", plain(`{"missing-block": {"result": null, "error": {"code": 1, "message": "x"}}}`), "missing-block must set exactly one of result, error, body or handler"},
		{"missing-block no kind", plain(`{"missing-block": {}}`), "missing-block must set exactly one of result, error, body or handler"},
		{"missing-block status without body", plain(`{"missing-block": {"result": null, "http-status": 404}}`), "missing-block.http-status is only used with body"},
		{"missing-block status out of range", plain(`{"missing-block": {"body": {}, "http-status": 4040}}`), "missing-block.http-status out of range - 4040"},
		{"missing-block error without code", plain(`{"missing-block": {"error": {"message": "x"}}}`), "missing-block.error needs a non-zero code and a message"},
		{"missing-block unknown handler", plain(`{"missing-block": {"handler": "solana"}}`), "unknown missing-block.handler - solana"},
		{"missing-block any-height with handler", plain(`{"missing-block": {"handler": "near", "any-height": true}}`), "missing-block.any-height is not used with handler"},
		{"local-result without local", plain(`{"local-result": "0x1"}`), "method 'm': local-result needs local: true"},
		{"local-result with handler", plain(`{"local": true, "local-result": "0x1", "local-handler": "chain-id"}`), "local-result and local-handler are mutually exclusive"},
		{"unknown local-handler", plain(`{"local-handler": "head"}`), "unknown local-handler - head"},
		{"unknown tag", plain(`{"tags": ["writes"]}`), "unknown tag - writes"},
		{"duplicate tag", plain(`{"tags": ["write", "write"]}`), "duplicate tag - write"},
		{"unknown workload", plain(`{"workload": "state"}`), "unknown workload - state"},
		{"unknown router", plain(`{"router": "trace"}`), "unknown router - trace"},
		{"unknown request fix", plain(`{"fixes": {"request": ["clamp"]}}`), "unknown fixes.request - clamp"},
		{"unknown response fix", plain(`{"fixes": {"response": ["null"]}}`), "unknown fixes.response - null"},
		{"duplicate fix", plain(`{"fixes": {"request": ["input-to-data", "input-to-data"]}}`), "duplicate fixes.request - input-to-data"},
		{"default-block-tag without parser", plain(`{"fixes": {"request": ["default-block-tag"]}}`), "fix 'default-block-tag' needs a tag-parser with a '.[N]' path"},
		{"default-block-tag with a jq parser", withParser(`{"type": "blockRef", "path": ".[0].block"}`, `{"fixes": {"request": ["default-block-tag"]}}`), "fix 'default-block-tag' needs a tag-parser with a '.[N]' path"},
		{"invalid result-block-field", plain(`{"result-block-field": ".[0"}`), "invalid result-block-field"},
		{"decoder on a jq type", withParser(`{"type": "blockRef", "path": ".[0]", "decoder": "state-read"}`, `{}`), "tag-parser decoder needs type 'decoder'"},
		{"decoder type without name", withParser(`{"type": "decoder", "path": ".[0]"}`, `{}`), "tag-parser decoder must be a lower-case dash-separated name - ''"},
		{"decoder with a bad name", withParser(`{"type": "decoder", "decoder": "StateRead"}`, `{}`), "tag-parser decoder must be a lower-case dash-separated name - 'StateRead'"},
		{"decoder with a bad path", withParser(`{"type": "decoder", "decoder": "state-read", "path": ".[0"}`, `{}`), "couldn't parse a jq path of method m"},
		{"unknown id-format", plain(`{"subscription": {"is-subscribe": true, "id-format": "decimal"}}`), "unknown subscription.id-format - decimal"},
		{"topics without subscribe", plain(`{"subscription": {"topics": ["newHeads"]}}`), "subscription topics and id-format need is-subscribe"},
		{"duplicate topic", plain(`{"subscription": {"is-subscribe": true, "topics": ["logs", "logs"]}}`), "invalid subscription topic 'logs'"},
		{"topic with a comma", plain(`{"subscription": {"is-subscribe": true, "topics": ["a,b"]}}`), "invalid subscription topic 'a,b'"},
		{
			"defaults with a per-method key",
			`{"spec": {"name": "test", "api-connectors": ["json-rpc"], "type": "plain"}, "defaults": {"local": true}, "methods": []}`,
			"defaults may only set bound, empty-result, missing-block, fixes, not 'local'",
		},
		{
			"defaults with an invalid value",
			`{"spec": {"name": "test", "api-connectors": ["json-rpc"], "type": "plain"}, "defaults": {"bound": {"type": "storage"}}, "methods": []}`,
			"unknown bound.type - storage",
		},
		{
			"bundle with defaults",
			`{"spec": {"name": "test", "type": "bundle"}, "spec-imports": [], "defaults": {"bound": {"type": "block"}}}`,
			"bundle spec defaults must be empty",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := fstest.MapFS{"spec.json": &fstest.MapFile{Data: []byte(tt.spec)}}
			err := specs.NewMethodSpecLoaderWithFs(fsys).Load()
			assert.ErrorContains(t, err, tt.expectedErr)
		})
	}
}

func TestInheritedSettingsAreValidatedTogether(t *testing.T) {
	parent := `{"spec": {"name": "parent", "api-connectors": ["json-rpc"], "type": "plain"},
		"methods": [{"name": "m", "settings": {"local": true, "local-result": "0x1"}}, {"name": "n", "tag-parser": {"type": "string", "path": ".[0].x"}}]}`
	tests := []struct {
		name        string
		child       string
		expectedErr string
	}{
		{"local-result set on the import", `[{"name": "m", "settings": {"local-result": "0x2"}}]`, ""},
		{"local turned off with the result kept", `[{"name": "m", "settings": {"local": false}}]`, "method 'm': local-result needs local: true"},
		{"local turned off and the result cleared", `[{"name": "m", "settings": {"local": false, "local-result": null}}]`, ""},
		{"handler added next to an inherited result", `[{"name": "m", "settings": {"local-handler": "chain-id"}}]`, "method 'm': local-result and local-handler are mutually exclusive"},
		{"default-block-tag on a non-index parser", `[{"name": "n", "settings": {"fixes": {"request": ["default-block-tag"]}}}]`, "method 'n': fix 'default-block-tag' needs a tag-parser with a '.[N]' path"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			child := `{"spec": {"name": "child", "api-connectors": ["json-rpc"], "type": "plain"}, "spec-imports": ["parent"], "methods": ` + tt.child + `}`
			fsys := fstest.MapFS{
				"parent.json": &fstest.MapFile{Data: []byte(parent)},
				"child.json":  &fstest.MapFile{Data: []byte(child)},
			}
			err := specs.NewMethodSpecLoaderWithFs(fsys).Load()
			if tt.expectedErr == "" {
				assert.NoError(t, err)
				return
			}
			assert.ErrorContains(t, err, tt.expectedErr)
		})
	}
}
