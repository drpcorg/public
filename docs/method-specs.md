# Method specs

Method specs define the per-chain RPC method behavior that drpc services enforce at runtime: which methods exist on each chain, which transports they speak (`json-rpc` / `rest` / `grpc` / `websocket`), whether each method is cacheable, whether it must stay on a single upstream ("sticky"), how to extract its block tag for cache-key derivation, and so on.

Specs are **data-driven**: nothing is hard-coded in Go. To add support for a new RPC method, add or edit a JSON spec file - don't add ad-hoc switches in code.

## Where specs live

JSON files under [`pkg/methods/specs/`](../pkg/methods/specs/) are embedded into the `specs` package via `//go:embed`, so every binary that imports it ships the complete spec set; nothing is distributed separately. Consumers may layer additional spec files from a directory with `NewMethodSpecLoaderWithExtraFs`.

Each file declares one *named spec*. The spec name (`spec.name`) is what `chains.yaml` references to attach a spec to a chain.

Every spec in the directory is loaded and validated, including specs that no chain and no bundle imports. Such *extension specs* (for example a websocket-only spec with a subscription only one consumer serves) are attached by name: `chains.yaml` lists them in `extra-method-specs` next to `method-spec`, in the `chain-settings.default` block, a protocol's `settings` or on a chain, resolved the same way as `method-spec` (the chain-level key wins; a list replaces the one it overrides, so repeat `drpc` when overriding the default). nodecore and dshackle ignore `extra-method-specs`.

## Spec file structure

```json
{
  "openrpc": "1.0.0",
  "info": {
    "title": "Human-readable title",
    "version": "1.0.0"
  },
  "spec": {
    "name": "eth-json-rpc",
    "api-connectors": ["json-rpc", "websocket"],
    "type": "plain"
  },
  "spec-imports": [
    "another-spec-name"
  ],
  "defaults": {
    "missing-block": { "error": { "code": -32000, "message": "header not found" } }
  },
  "methods": [
    {
      "name": "eth_blockNumber",
      "group": "common",
      "settings": { "cacheable": false },
      "tag-parser": { "type": "blockNumber", "path": ".[0]" }
    }
  ]
}
```

### `spec` block

- `name` (string, required) — the spec identifier. Must be unique across all loaded specs.
- `type` (string, required) — either `plain` or `bundle`:
  - `plain` — a spec that contributes its own `methods` and declares its own `api-connectors`.
  - `bundle` — a spec that imports one or more other specs via `spec-imports` and exposes the union. A bundle must not declare `api-connectors` or `methods` of its own.
- `api-connectors` (array of strings) — which transports this spec applies to. Allowed values: `json-rpc`, `tendermint`, `rest`, `grpc`, `websocket`, `rest-indexer`, `rest-additional`, `grpc-additional`. **Required on plain specs**, **forbidden on bundle specs**.

  > **⚠️ Order is significant.** the service iterates `api-connectors` in the order written and selects the connector for each method in that order. List the transports from preferred to least preferred for the methods in this spec — the first entry is what the service will try first when more than one of these connectors is configured on an upstream.

### `spec-imports`

An array of other spec names to merge into this one. Used by bundle specs (e.g. `eth.json` imports `eth-json-rpc` and `eth-websocket` to produce the chain-level `eth` spec).

#### Re-declaring an imported method

A plain spec may declare a method that one of its imports already has. The two are merged key by key:

- Each key under `settings`, plus `group` and `tag-parser`, is one unit. A key the re-declaration does not write is inherited from the import, so `{"name": "eth_getLogs", "settings": {"bound": {"type": "state"}}}` keeps the import's tag-parser, group, dispatch, cacheable and every other setting.
- A key that is written replaces the inherited value as a whole, whatever the value: `false`, `""`, `[]` and `null` all override. Objects are not merged field by field: a written `bound` or `missing-block` replaces the imported one. `null` resets a key to its default (absent), for example `"tag-parser": null` or `"missing-block": null`.
- Defaults (`cacheable: true`, `group: common`, `grpc.call-type: unary`) are applied after the merge, so an import's default is never inherited as if it were written.
- `enabled: false` removes the inherited method from every group. `enabled` itself is never inherited.
- Rules that combine settings (dispatch vs local, `local-result` needs `local`, ...) are checked on the merged method.

Imports nest: a re-declaration inherits from the import's merged method, which may itself be a re-declaration.

### `defaults`

An optional object with the same shape as `settings`, limited to the keys `bound`, `empty-result`, `missing-block` and `fixes`. Every method entry **of this file** gets these keys unless it writes the key itself (`null` included). Defaults count as written by the entry, so they override an import when the entry re-declares an imported method, and they do not reach methods the file only inherits. Bundle specs cannot have defaults.

### `methods` entries

Each method object:

- `name` (string, required) — the RPC method identifier as the client sends it (e.g. `eth_blockNumber`, `getBlock` for Algorand, `POST#/info` for REST endpoints).
- `group` (string) — logical grouping used by routing and per-group toggles (nodecore `methods.enable: [trace]`). **_Default_**: `common`, or the imported method's group for a re-declaration. Special groups include `filter` (filter-style sticky methods) and `sub` (subscription methods). Do not use groups for routing classes: use `tags`, `workload` and `router`.
- `enabled` (bool) — set to `false` to declare a method but turn it off by default. **_Default_**: `true`.
- `settings` (object) — see below.
- `tag-parser` (object) — see below.

### `settings`

```json
"settings": {
  "cacheable": false,
  "enforce-integrity": false,
  "local": false,
  "dispatch": "broadcast",
  "sticky": { "send-sticky": false, "create-sticky": false },
  "subscription": { "is-subscribe": false, "type": "base", "method": "subscribe", "unsubscribe-method": "unsubscribe" },
  "grpc": { "call-type": "server-stream-finite" },
  "bound": { "type": "state", "require": "height" },
  "empty-result": { "values": [null, "0x"], "uncertain": true },
  "missing-block": { "result": null },
  "local-result": "0x2a",
  "local-handler": "provider-head",
  "tags": ["write"],
  "workload": "call",
  "router": "call",
  "fixes": { "request": ["default-block-tag"], "response": [] },
  "stream-response": true,
  "result-block-field": ".blockNumber"
}
```

Every key is shown for reference; some exclude each other. The keys from `bound` on describe routing and response policy for dproxy; `bound`, `stream-response`, `local-result` and `local-handler` are meant for nodecore too. A consumer that does not know a key ignores it.

- `cacheable` (bool) — whether responses for this method are eligible for caching. **_Default_**: `true`. Cache policies in [Cache](04-cache.md) only apply to methods marked cacheable.
- `enforce-integrity` (bool) — when `true`, the [integrity](05-upstream-config.md#integrity) check runs for this method (block-number / head consistency). **_Default_**: `false`. Typically set on `eth_blockNumber`, `eth_getBlockByNumber`.
- `local` (bool) — when `true`, the method is synthesized inside the service without calling any upstream (e.g. capability discovery methods).
- `sticky` (object) — pins a request to a single upstream:
  - `create-sticky: true` — this method *creates* an upstream-bound resource (e.g. `eth_newFilter` returns a filter ID that only the originating node knows). the service records which upstream served the request and prefixes the returned identifier so subsequent calls can be routed back.
  - `send-sticky: true` — this method *consumes* a previously created sticky resource (e.g. `eth_getFilterChanges`). the service extracts the upstream identifier from the request payload and routes back to the same upstream.
  - The two flags are mutually exclusive.
- `subscription` (object) — only relevant on WebSocket-style methods:
  - `is-subscribe: true` — declares this method as a subscription open call.
  - `type` (string) — the wire model of the subscription. **_Default_**: `base`.
    - `base` — the JSON-RPC subscription model (`eth_subscribe`, Solana and Substrate subscriptions): the ack result is a subscription id, events are notifications named `method` carrying `params.subscription` and `params.result`, and `unsubscribe-method` takes the subscription id.
    - `channel` — the go-jsonrpc channel model (celestia-node): the ack result is a per-connection channel id, events are `xrpc.ch.val` notifications with `params: [channelId, value]`, the node closes a channel with `xrpc.ch.close`, and `unsubscribe-method` (`xrpc.cancel`) takes the id of the *original subscribe request* and is never answered.
  - `method` (string) — the notification method name the node emits for this subscription's events (`eth_subscription`, `xrpc.ch.val`).
  - `unsubscribe-method` (string) — the paired unsubscribe method.
  - `topics` (array of strings) — the topics the subscribe method accepts as its first param (`eth_subscribe`: `newHeads`, `logs`, ...). Needs `is-subscribe`.
  - `id-format` (string) — the subscription id in the ack: `hex` (**_Default_**) or `number` (Solana). Needs `is-subscribe`.
- `dispatch` (string) — optional fan-out execution policy for unary methods. Supported values:
  - `broadcast` — the service sends the same request to every matching available upstream, waits for fan-out to complete, and returns the first successful response in selected-upstream order (not the fastest response). This is intended for transaction propagation methods such as `eth_sendRawTransaction`. If all upstreams fail, the service returns a deterministic upstream/protocol error. It is gated by `chain-defaults.<chain>.dispatch.broadcast`.
  - `maximum-value` — the service sends the request to every matching available upstream and returns the successful response with the largest hex quantity result. This is intended for nonce-like methods such as `eth_getTransactionCount`. Invalid/error responses are ignored if at least one valid value exists. It is gated by `chain-defaults.<chain>.dispatch.maximum-value`.
  - `not-null` — the service tries matching upstreams sequentially and returns the first successful non-`null` response. A successful JSON-RPC `null` is treated as a possible indexing lag miss for that upstream, so the service tries the next candidate. If all candidates return `null`, the first `null` response is returned. Stream responses are treated as valid non-null responses and returned immediately. This policy is used for lookup methods such as transaction, receipt and block lookups. It is gated by `chain-defaults.<chain>.dispatch.not-null`.
  - All dispatch policy toggles are disabled by default in `default` mode and enabled by default in `strict` mode.
  - Dispatch methods must not be `local`, `subscription`, or sticky methods. Fan-out policies (`broadcast`, `maximum-value`) bypass the normal cache processor path because one client request intentionally maps to multiple upstream calls. `not-null` also bypasses the cache path so a cached `null` cannot prevent retrying another upstream.
  - Dispatch increases upstream load and usually makes latency depend on the slowest selected upstream, bounded by existing connector/request timeouts.

- `grpc` (object) — only in specs whose `api-connectors` include `grpc` or `grpc-additional`:
  - `call-type` (string) — `unary` (the default when the block is absent; only streaming methods carry an annotation), `server-stream-subscription` (an unbounded live stream such as Sui's `SubscribeCheckpoints`; the node ending it is a failure, reported as `UNAVAILABLE`) or `server-stream-finite` (a bounded stream such as `ListCheckpoints`; the node ending it is normal completion, `OK`). Arity is **not encoded on the gRPC wire**, so the spec is the only source of it. Both streaming types are treated as subscriptions by the router: one upstream stream per client, no retries, hedges, caching or quorum, and no sharing between clients in this version. Client-streaming/bidi methods are never listed — absence is the rejection.
  - `subscription` settings are rejected on gRPC methods: `grpc.call-type` carries that information.
  - In gRPC specs every method `name` is the full method string (`/sui.rpc.v2.LedgerService/GetObject`, exact-match lookup, no templates) and must match the `/package.Service/Method` shape. the streaming call types are mutually exclusive with `sticky`, `dispatch` and `cacheable: true` (and default to non-cacheable).

- `bound` (object) — the provider data a request needs; routing sends it only to providers whose bounds cover it:
  - `type` (string, required) — the lower-bound kind: `state`, `block`, `tx`, `receipts`, `logs`, `trace`, `proof`, `slot`, `blob`, `epoch`, or `none` (no bound check, also to turn off an inherited one).
  - `require` (string) — `height` (**_Default_**: the height the tag-parser extracts must be within the provider's range), `range` (both ends of an extracted from/to range), `not-pruned` (a provider with full history of `type`), `head` (a provider at the chain head), `first-available` (the request asks for the provider's first available height, `getFirstAvailableBlock`). `none` takes no `require`.
  - `with-body` (bool) — the provider must also keep block bodies at that height (block replay, traces).
- `empty-result` (object) — which results count as empty, so that the request is retried on another provider:
  - `values` (array of JSON values) — results that are empty, compared in compact form, e.g. `[null, "0x", [], {"data": []}]`.
  - `check` (string) — a content check the consumer implements: `pruned-block-body` (a block with transactions in its header but `"transactions":[]`), `beacon-blob-list` (a beacon blob list body without blobs), `solana-incomplete-tx` (a Solana transaction with `"innerInstructions":null`).
  - `uncertain` (bool) — an empty answer from one provider is not trusted: ask others before returning it.
  - At least one of `values`, `check` is required.
- `missing-block` (object) — the answer when no provider has the requested height yet (at or past the head). Exactly one of:
  - `result` (JSON value) — a successful JSON-RPC result, `null` included.
  - `error` (`{"code": int, "message": string}`) — a JSON-RPC error. `{height}` in the message is replaced by the requested height.
  - `body` (JSON value) with optional `http-status` (**_Default_**: 200) — a REST answer.
  - `handler` (string) — a response the consumer builds: `near`, `aptos`.

  Plus `any-height` (bool): also answer a height below the head and a request without a height. Not with `handler`, which decides itself.
- `local-result` (JSON value) — the static result of a `local` method (`"0x2a"`, `[]`, `{"peers": 15}`). Needs `local: true`; `null` means absent, so a local method cannot answer a static `null`.
- `local-handler` (string) — names the consumer function that answers the method without an upstream: `provider-head`, `provider-first-slot`, `chain-id`, `net-version`, `web3-sha3`, `rpc-modules`, `unruggable`. It does not imply `local`: a consumer without the handler serves the method as usual. Exclusive with `local-result`.
- `tags` (array of strings) — routing classes, from a closed list (see [Tags](#tags)). A re-declaration that writes `tags` replaces the inherited list; `[]` clears it.
- `workload` (string) — the rating cluster: `call`, `logs`, `heavy`, `filter`, `trace`, `debug`, `common`. Absent: the consumer derives it (from `group` for trace/debug).
- `router` (string) — the consumer router for the method: `call`, `logs`, `transaction-by-hash`.
- `fixes` (object) — named request and response rewrites the consumer applies:
  - `request`: `clamp-logs-to-head` (clamp a log filter's `toBlock` to the head), `default-block-tag` (add `latest` when the block argument is missing; needs a tag-parser with a `.[N]` path, which gives the position), `input-to-data` (rename the call object's `input` to `data`), `parse-params` (only decode the params, so a malformed request is rejected with the other fixes; every request fix decodes them).
  - `response`: `neither-result-nor-error-as-null` (an upstream error "there is neither result nor error" becomes `result: null`).
- `stream-response` (bool) — `true` lets the consumer pass the upstream response through as a stream, `false` makes it read the whole response first; absent leaves it to the consumer.
- `result-block-field` (string) — a [gojq](https://github.com/itchyny/gojq) path to the block number in the result (`.blockNumber`, `.number`, `.[0].blockNumber`).

### Tags

| Tag | Meaning |
| --- | --- |
| `write` | Submits a transaction or a bundle to the network. |
| `bundle` | Submits an MEV bundle (also tagged `write`). |
| `volatile` | The result changes between identical calls at the same head; not used for determinism checks. |
| `validate-params` | The consumer validates the params before routing. |
| `provider-switch` | The answer may come from another provider than the one first selected. |
| `tx-lookup` | Looks up a transaction by hash; the result tells whether it is mined. |
| `head-only` | The chain's native node answers it correctly only at the head; other heights go to the other client (Hyperliquid: hl-node vs reth). |
| `native-tx-diff` | Node clients answer differently because of chain-native system transactions (Hyperliquid). |
| `archive-only` | Needs an archive provider at any height. |
| `archive-historical` | Needs an archive provider below the head. |
| `flashblocks` | Pending (preconfirmed) reads and submissions go to Flashblocks providers (Base). |

### `tag-parser`

Used by the cache subsystem to extract a block tag (or other key component) from the request params, and by routing to find the height a request needs (see `bound`). Without a tag parser, methods that take a block tag would all hash to the same cache key.

```json
"tag-parser": {
  "type": "blockNumber",
  "path": ".[1]"
}
```

- `path` (string, required except for `decoder`) — a [gojq](https://github.com/itchyny/gojq) query against the request `params` array.
- `type` (string, required) — declares how the extracted value is interpreted:
  - `blockNumber` — a hex block number or a tag (`latest`, `earliest`, `pending`, `finalized`, `safe`).
  - `blockRef` — a block hash, hex number, or tag.
  - `object` — a generic JSON object (the parser returns it as-is for cache-key composition).
  - `string` — a plain string value.
  - `blockRange` — a `{from, to}` range; used for log-style queries.
  - `decoder` — the value at `path` (or, without `path`, the whole request, e.g. a REST path or body) is decoded by a decoder the consumer registers under the name in `decoder` (`"decoder": "solana-configuration"`). The library's `Parse` returns nothing for it, so a consumer that only knows the jq types (nodecore's cache and finality checks) treats the method as having no tag-parser. Use it only where no jq type fits.
- `decoder` (string) — the decoder name, lower-case words joined by `-`; only with `type: decoder`. Consumers validate the name against their registry at startup.

dproxy reads the height for `bound` from the tag-parser: a jq `blockRef` (or `blockNumber` on a `state` bound) as a block tag or EIP-1898 object, a `blockNumber` on a `block` bound as a block number, a `blockNumber` on a `trace` bound as a `trace_callMany` block (absent is latest). EVM methods it has a typed form for (`eth_getBlockByHash`, `eth_getLogs`, state reads, Solana `getBlock`, ...) are read from that form instead. The decoders it registers: `block-tag`, `block-number`, `block-hash`, `tx-hash`, `log-filter`, `block-filter`, `trace-tx`, `starknet-block-tag`, `bitcoin-hash`, `solana-configuration`, `near-params`, `near-tx`, `aztec-block-number`, `celestia-height`, `stellar-ledger-range`, `stellar-toid-range`, `stellar-tx-hash`; REST: `tron-block-num` and `tron-block-id-or-num` (`path` names the body or query field), `beacon-block-id`, `beacon-epoch`, `algorand-round`, `aptos-block-height`, `aptos-ledger-version`, `aptos-ledger-version-query` (`path` names the query parameter), `stellar-ledger-sequence`, `stellar-toid-path`, `stellar-cursor-query`. A `logs` bound is checked against the kind in the chain's `getlogs-bound` setting in `chains.yaml` (`receipts`, `state`, default `block`).

## REST method routing

For specs with `api-connectors: ["rest"]` or `api-connectors: ["rest-additional"]`, method names follow the convention `VERB#/path/template`. Wildcards in the template (`*`) capture path segments. At request time, the HTTP server matches the incoming `METHOD /path` against the registered templates - see [`MatchRestMethod`](../pkg/methods/helpers.go) - and the captured segments are forwarded to the upstream as `PathParams`.

Example (Hyperliquid):

```json
{
  "spec": {
    "name": "hyperliquid-rest-additional",
    "api-connectors": ["rest-additional"],
    "type": "plain"
  },
  "methods": [
    {
      "name": "POST#/info",
      "group": "additional",
      "params": [],
      "settings": {
        "cacheable": false
      }
    },
    {
      "name": "POST#/exchange",
      "group": "additional",
      "params": [],
      "settings": {
        "cacheable": false
      }
    }
  ]
}
```

`rest-additional` is reserved for specs that augment an upstream whose primary transport is something else. An upstream cannot consist of only `rest-additional` connectors (see [Upstream config](05-upstream-config.md#connectors)).

## A second gRPC port: the `grpc-additional` connector

`grpc-additional` is the gRPC twin of `rest-additional`: the same `/package.Service/Method` naming, the same `grpc` settings, served by a second gRPC endpoint of the same upstream. java-tron is the motivating case - `protocol.Wallet` on the full-node port and `protocol.WalletSolidity` (confirmed data only) on the solidity port, with no URL path to tell them apart. A plain spec may declare both `grpc` and `grpc-additional`; its methods are then routed on either port (`tron-grpc-database` does this for `protocol.Database`, which java-tron serves on every gRPC port). Reflection (`GetGrpcServices`) advertises services from both connectors. Like `rest-additional`, it is an additional connector (`IsAdditionalApiConnectorType` is true for it): it augments an upstream whose primary gRPC transport is `grpc`, and an upstream cannot consist of only `grpc-additional` connectors.

## Dual-shape methods: the `tendermint` connector

The Tendermint/CometBFT RPC serves one method set over two wire shapes on the same port: JSON-RPC on `POST /` and URI calls on `GET /<method>?<args>`. The connector picks its shape from the incoming request, so **each tendermint method is declared twice in the spec** — once under its JSON-RPC name and once as a `GET#/...` route:

```json
{
  "spec": {
    "name": "cosmos-tendermint",
    "api-connectors": ["tendermint"],
    "type": "plain"
  },
  "methods": [
    {
      "name": "status",
      "params": [],
      "settings": {
        "cacheable": false
      }
    },
    {
      "name": "GET#/status",
      "params": [],
      "settings": {
        "cacheable": false
      }
    }
  ]
}
```

Both entries resolve to the same `tendermint` connector: the plain name via exact JSON-RPC method lookup, the `GET#/...` name via the REST path matcher. Adding a tendermint method means adding both entries — otherwise it is reachable over only one of the two shapes.

Every cosmos method is declared `cacheable: false`, for two independent reasons: the LCD selects historical state with the `x-cosmos-block-height` **header**, which is deliberately excluded from the REST cache key, and CometBFT's `height` argument is optional (an omitted height means *latest*), which no tag parser currently detects.

Every polkadot method is `cacheable: false` for the same second reason: a substrate state read takes an **optional** block-hash argument, so `chain_getHeader []` (meaning *latest*) and `chain_getHeader ["0x…"]` (immutable) are the same spec entry, and an omitted ref is not something a tag parser detects. Polkadot also addresses history by block *hash* rather than height, which the finalization checks — built around block numbers — cannot evaluate.

The `avail` spec shows the other way to extend a family: rather than a bundle, it is a *plain* spec that imports the `polkadot` bundle and adds Avail's own `kate_*` / `mmr_*` methods on top. A plain spec may only import specs whose connector set matches its own exactly, which is why it declares both `json-rpc` and `websocket`.

## Bundle example

A bundle stitches together transport-specific plain specs:

```json
{
  "openrpc": "1.0.0",
  "info": { "title": "Ethereum JSON-RPC and websocket methods", "version": "1.0.0" },
  "spec": {
    "name": "eth",
    "type": "bundle"
  },
  "spec-imports": [
    "eth-json-rpc",
    "eth-websocket"
  ]
}
```

The resulting `eth` spec carries every method declared by `eth-json-rpc` plus every method declared by `eth-websocket`, attached to the corresponding `api-connectors`.

The `tron` bundle is the multi-transport example: it composes `tron-json-rpc` (Ethereum-compatible `/jsonrpc`), `tron-rest` (the canonical `/wallet/*` HTTP API), `tron-rest-solidity` (a `rest-additional` mirror over `/walletsolidity/*` for confirmed-only reads), and the gRPC equivalents `tron-grpc` (`protocol.Wallet` on `grpc`), `tron-grpc-solidity` (`protocol.WalletSolidity` on `grpc-additional`) and `tron-grpc-database` (`protocol.Database`, served by java-tron on every gRPC port, hence declared on both). The resulting `tron` spec carries methods across five connectors at once.

A bundle can also import other bundles: `cosmos-evm` is `["eth", "cosmos"]`, for Cosmos SDK chains with an EVM module (Injective and the like) whose nodes expose the EVM JSON-RPC alongside the Tendermint RPC, LCD REST and gRPC endpoints. Both halves keep their own behaviour — the eth methods stay cacheable with their tag parsers, the cosmos methods stay `cacheable: false`. Same-level imports may not define the same method name, so this composition only works because the two method sets are disjoint. Point any such chain at it via `method-spec: "cosmos-evm"`.

`astar` imports `["eth", "polkadot"]` the same way, because an Astar node serves the EVM RPC and the substrate RPC from the same endpoint, but it is a plain `json-rpc` + `websocket` spec so it can re-declare `system_health` as forwarded (not `local`). `celestia` imports `celestia-tendermint` (a plain spec over `cosmos-tendermint` that forwards `health`), `cosmos-rest` and `cosmos-grpc` instead of the whole `cosmos` bundle for the same reason.

`monad` and `robinhood` import `eth` and clear the `provider-head` handler of `eth_blockNumber`: those nodes must answer it themselves. `drpc` is imported by nothing; it holds `drpc_unruggable` and every chain gets it through `extra-method-specs` in the `chains.yaml` defaults. `hyperliquid-websocket` (`hl_subscribe`) and `polkadot-legacy-websocket` (`transaction_unstable_submitAndWatch`) are imported by nothing either: dRPC serves those subscriptions, so only the `hyperliquid` protocol, `astar` and the polkadot-type protocols attach them in `chains.yaml`, and `tron` attaches `eth-websocket` the same way, keeping the `tron` bundle without a websocket connector for nodecore.

`algorand-extra` and `solana-extra` carry routing requirements for provider-advertised methods outside the standard bundles. The Solana extension includes the legacy spelling `getRecentBlockHash`, distinct from `getRecentBlockhash` in the bundle.

`eth-extra` holds EVM methods some providers serve outside `eth` (`eth_sendBundle`, four geth `debug_` account methods, the raw-transaction-by-index getters); it is imported by nothing, so nodecore does not advertise them, and every chain gets it through the `chains.yaml` defaults. `hyperliquid-eth-extra` imports it and tags the raw-transaction getters `native-tx-diff`; the `hyperliquid` protocol attaches it instead. `base` imports `eth` and tags the Flashblocks methods; Base mainnet points at `base-mainnet`, which imports `base` and adds the archive tags (its full nodes omit the nonce of old transactions).

## Shipped specs

The `specs` package embeds the specs below (see [`pkg/methods/specs/`](../pkg/methods/specs/)). They split into **bundles**, which compose transport-specific specs, and **plain** specs, which declare their own methods and `api-connectors` (see [`spec` block](#spec-block)).

### Bundles

| Spec | Composed from |
| --- | --- |
| `eth` | `eth-json-rpc`, `eth-websocket` |
| `solana` | `solana-json-rpc`, `solana-websocket` |
| `klaytn` | `klaytn-json-rpc`, `klaytn-websocket` |
| `hyperliquid` | `hyperliquid-eth`, `hyperliquid-rest-additional` |
| `tron` | `tron-json-rpc`, `tron-rest`, `tron-rest-solidity`, `tron-grpc`, `tron-grpc-solidity`, `tron-grpc-database` |
| `bitcoin` | `bitcoin-json-rpc`, `bitcoin-esplora` |
| `algorand` | `algorand-json-rpc`, `algorand-rest` |
| `near` | `near-json-rpc` |
| `starknet` | `starknet-json-rpc` |
| `stellar` | `stellar-json-rpc`, `stellar-horizon` |
| `ton` | `ton-http-v2`, `ton-index-v3` |
| `cosmos` | `cosmos-tendermint`, `cosmos-rest`, `cosmos-grpc` |
| `sui` | `sui-grpc` |
| `polkadot` | `polkadot-json-rpc`, `polkadot-websocket` |
| `cosmos-evm` | `eth`, `cosmos` |
| `celestia` | `celestia-json-rpc`, `celestia-websocket`, `celestia-grpc`, `celestia-tendermint`, `cosmos-rest`, `cosmos-grpc` |

### Plain specs

Grouped by the transports they declare:

| `api-connectors` | Specs |
| --- | --- |
| `json-rpc`, `websocket` | `arbitrum`, `astar`, `avail`, `base`, `base-mainnet`, `cronos_zkevm`, `drpc`, `eth-extra`, `eth-json-rpc`, `fantom`, `filecoin`, `harmony_0`, `harmony_1`, `hyperliquid-eth`, `hyperliquid-eth-extra`, `klaytn-json-rpc`, `linea`, `mantle`, `monad`, `optimism`, `polkadot-json-rpc`, `polygon`, `polygon_zkevm`, `robinhood`, `rootstock`, `scroll`, `sei`, `solana-json-rpc`, `viction`, `zk` |
| `json-rpc` | `algorand-json-rpc`, `aztec`, `bitcoin-json-rpc`, `celestia-json-rpc`, `near-json-rpc`, `starknet-json-rpc`, `stellar-json-rpc`, `tron-json-rpc` |
| `websocket` | `celestia-websocket`, `eth-websocket`, `hyperliquid-websocket`, `klaytn-websocket`, `polkadot-legacy-websocket`, `polkadot-websocket`, `solana-websocket` |
| `tendermint` | `celestia-tendermint`, `cosmos-tendermint` |
| `rest` | `algorand-rest`, `aptos`, `cosmos-rest`, `eth-beacon-chain`, `stellar-horizon`, `ton-http-v2`, `tron-rest` |
| `rest-indexer` | `ton-index-v3` |
| `grpc` | `celestia-grpc`, `cosmos-grpc`, `sui-grpc`, `tron-grpc` |
| `grpc`, `grpc-additional` | `tron-grpc-database` |
| `rest-additional` | `bitcoin-esplora`, `hyperliquid-rest-additional`, `tron-rest-solidity` |
| `grpc-additional` | `tron-grpc-solidity` |

## Adding a new method

1. Find or create the relevant plain spec under `pkg/methods/specs/` (one per transport).
2. Append a `methods[]` entry. The minimum is `{ "name": "<method_name>" }`; everything else defaults sensibly (`cacheable: true`, `group: "common"`).
3. If the method takes a block tag and should be cache-aware, add a `tag-parser`.
4. If the method opens or consumes a server-side resource (filters, subscriptions), set the appropriate `sticky` or `subscription` flags.
5. To change a method for one chain only, re-declare it in that chain's spec with just the keys that differ (see [Re-declaring an imported method](#re-declaring-an-imported-method)).
6. Rebuild the binary. There is no Go change required.

> The embedded spec set is the source of truth - a service loads it once at startup via `specs.NewMethodSpecLoader().Load()`. `NewMethodSpecLoaderWithExtraFs(fs)` layers extra spec files from a directory on top of the embedded set (add-only: an extra spec may not reuse an embedded spec name); `NewMethodSpecLoaderWithFs(fs)` replaces the embedded set entirely and exists for tests. The library reads no environment variables - a consumer that wants a configurable spec directory maps its own environment variable to the extra-FS loader in its own `main.go`.
