package specs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/bytedance/sonic"
	"github.com/itchyny/gojq"
)

// BoundType names the provider data a request reads, as in the provider lower bounds.
type BoundType string

const (
	BoundTypeState    BoundType = "state"
	BoundTypeBlock    BoundType = "block"
	BoundTypeTx       BoundType = "tx"
	BoundTypeReceipts BoundType = "receipts"
	BoundTypeLogs     BoundType = "logs"
	BoundTypeTrace    BoundType = "trace"
	BoundTypeProof    BoundType = "proof"
	BoundTypeSlot     BoundType = "slot"
	BoundTypeBlob     BoundType = "blob"
	BoundTypeEpoch    BoundType = "epoch"
	// BoundTypeNone turns off the bound check, also an inherited one.
	BoundTypeNone BoundType = "none"
)

// BoundRequire says which part of the provider's range of the bound type is needed.
type BoundRequire string

const (
	BoundRequireHeight         BoundRequire = "height"
	BoundRequireRange          BoundRequire = "range"
	BoundRequireNotPruned      BoundRequire = "not-pruned"
	BoundRequireHead           BoundRequire = "head"
	BoundRequireFirstAvailable BoundRequire = "first-available"
)

type Bound struct {
	Type     BoundType    `json:"type"`
	Require  BoundRequire `json:"require"`
	WithBody bool         `json:"with-body"`
}

type EmptyResultCheck string

const (
	EmptyResultCheckPrunedBlockBody    EmptyResultCheck = "pruned-block-body"
	EmptyResultCheckBeaconBlobList     EmptyResultCheck = "beacon-blob-list"
	EmptyResultCheckSolanaIncompleteTx EmptyResultCheck = "solana-incomplete-tx"
)

type EmptyResult struct {
	// Values are results, as JSON, that count as empty; compacted on load.
	Values    []json.RawMessage `json:"values"`
	Check     EmptyResultCheck  `json:"check"`
	Uncertain bool              `json:"uncertain"`
	NullAs    json.RawMessage   `json:"null-as"`
}

type MissingBlockHandler string

const (
	MissingBlockHandlerNear  MissingBlockHandler = "near"
	MissingBlockHandlerAptos MissingBlockHandler = "aptos"
)

type MissingBlockKind string

const (
	MissingBlockKindResult  MissingBlockKind = "result"
	MissingBlockKindError   MissingBlockKind = "error"
	MissingBlockKindBody    MissingBlockKind = "body"
	MissingBlockKindHandler MissingBlockKind = "handler"
)

// MissingBlockHeightPlaceholder in an error message stands for the requested height.
const MissingBlockHeightPlaceholder = "{height}"

type MissingBlockError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type MissingBlock struct {
	// Result is kept raw, so a JSON null result is "null", not absent.
	Result     json.RawMessage     `json:"result"`
	Error      *MissingBlockError  `json:"error"`
	HTTPStatus int                 `json:"http-status"`
	Body       json.RawMessage     `json:"body"`
	Handler    MissingBlockHandler `json:"handler"`
	// AnyHeight also answers a height below the head or an untagged request.
	AnyHeight bool `json:"any-height"`
}

// Kind reports which answer the entry declares; validation allows exactly one.
func (m MissingBlock) Kind() MissingBlockKind {
	switch {
	case m.Result != nil:
		return MissingBlockKindResult
	case m.Error != nil:
		return MissingBlockKindError
	case m.Body != nil:
		return MissingBlockKindBody
	case m.Handler != "":
		return MissingBlockKindHandler
	}
	return ""
}

type LocalHandler string

const (
	LocalHandlerProviderHead      LocalHandler = "provider-head"
	LocalHandlerProviderFirstSlot LocalHandler = "provider-first-slot"
	LocalHandlerChainId           LocalHandler = "chain-id"
	LocalHandlerNetVersion        LocalHandler = "net-version"
	LocalHandlerWeb3Sha3          LocalHandler = "web3-sha3"
	LocalHandlerRpcModules        LocalHandler = "rpc-modules"
	LocalHandlerUnruggable        LocalHandler = "unruggable"
)

type MethodTag string

const (
	TagWrite             MethodTag = "write"
	TagBundle            MethodTag = "bundle"
	TagVolatile          MethodTag = "volatile"
	TagValidateParams    MethodTag = "validate-params"
	TagProviderSwitch    MethodTag = "provider-switch"
	TagTxLookup          MethodTag = "tx-lookup"
	TagHeadOnly          MethodTag = "head-only"
	TagNativeTxDiff      MethodTag = "native-tx-diff"
	TagArchiveOnly       MethodTag = "archive-only"
	TagArchiveHistorical MethodTag = "archive-historical"
	TagFlashblocks       MethodTag = "flashblocks"
)

type Workload string

const (
	WorkloadCall   Workload = "call"
	WorkloadLogs   Workload = "logs"
	WorkloadHeavy  Workload = "heavy"
	WorkloadFilter Workload = "filter"
	WorkloadTrace  Workload = "trace"
	WorkloadDebug  Workload = "debug"
	WorkloadCommon Workload = "common"
)

type Router string

const (
	RouterCall              Router = "call"
	RouterLogs              Router = "logs"
	RouterTransactionByHash Router = "transaction-by-hash"
)

type RequestFix string

const (
	RequestFixClampLogsToHead RequestFix = "clamp-logs-to-head"
	RequestFixDefaultBlockTag RequestFix = "default-block-tag"
	RequestFixInputToData     RequestFix = "input-to-data"
	RequestFixParseParams     RequestFix = "parse-params"
)

type ResponseFix string

const (
	ResponseFixNeitherResultNorErrorAsNull ResponseFix = "neither-result-nor-error-as-null"
)

type Fixes struct {
	Request  []RequestFix  `json:"request"`
	Response []ResponseFix `json:"response"`
}

type SubscriptionIDFormat string

const (
	SubscriptionIDFormatHex    SubscriptionIDFormat = "hex"
	SubscriptionIDFormatNumber SubscriptionIDFormat = "number"
)

var (
	boundTypes          = []BoundType{BoundTypeState, BoundTypeBlock, BoundTypeTx, BoundTypeReceipts, BoundTypeLogs, BoundTypeTrace, BoundTypeProof, BoundTypeSlot, BoundTypeBlob, BoundTypeEpoch, BoundTypeNone}
	boundRequires       = []BoundRequire{BoundRequireHeight, BoundRequireRange, BoundRequireNotPruned, BoundRequireHead, BoundRequireFirstAvailable}
	emptyResultChecks   = []EmptyResultCheck{EmptyResultCheckPrunedBlockBody, EmptyResultCheckBeaconBlobList, EmptyResultCheckSolanaIncompleteTx}
	missingBlockHandler = []MissingBlockHandler{MissingBlockHandlerNear, MissingBlockHandlerAptos}
	localHandlers       = []LocalHandler{LocalHandlerProviderHead, LocalHandlerProviderFirstSlot, LocalHandlerChainId, LocalHandlerNetVersion, LocalHandlerWeb3Sha3, LocalHandlerRpcModules, LocalHandlerUnruggable}
	methodTags          = []MethodTag{TagWrite, TagBundle, TagVolatile, TagValidateParams, TagProviderSwitch, TagTxLookup, TagHeadOnly, TagNativeTxDiff, TagArchiveOnly, TagArchiveHistorical, TagFlashblocks}
	workloads           = []Workload{WorkloadCall, WorkloadLogs, WorkloadHeavy, WorkloadFilter, WorkloadTrace, WorkloadDebug, WorkloadCommon}
	routers             = []Router{RouterCall, RouterLogs, RouterTransactionByHash}
	requestFixes        = []RequestFix{RequestFixClampLogsToHead, RequestFixDefaultBlockTag, RequestFixInputToData, RequestFixParseParams}
	responseFixes       = []ResponseFix{ResponseFixNeitherResultNorErrorAsNull}
	subscriptionFormats = []SubscriptionIDFormat{SubscriptionIDFormatHex, SubscriptionIDFormatNumber}
)

// defaultableSettings are the settings keys a spec-level "defaults" object may set.
var defaultableSettings = []string{"bound", "empty-result", "missing-block", "fixes"}

var (
	decoderNamePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	argIndexPattern    = regexp.MustCompile(`^\.\[([0-9]+)\]$`)
)

func checkEnum[T ~string](name string, value T, allowed []T) error {
	if !slices.Contains(allowed, value) {
		return fmt.Errorf("unknown %s - %s", name, value)
	}
	return nil
}

func checkEnumList[T ~string](name string, values []T, allowed []T) error {
	for i, value := range values {
		if err := checkEnum(name, value, allowed); err != nil {
			return err
		}
		if slices.Contains(values[:i], value) {
			return fmt.Errorf("duplicate %s - %s", name, value)
		}
	}
	return nil
}

func (b *Bound) validate() error {
	if b.Type == "" {
		return errors.New("bound.type is required")
	}
	if err := checkEnum("bound.type", b.Type, boundTypes); err != nil {
		return err
	}
	if b.Require != "" {
		if err := checkEnum("bound.require", b.Require, boundRequires); err != nil {
			return err
		}
	}
	if b.Type == BoundTypeNone && (b.Require != "" || b.WithBody) {
		return errors.New("bound.type 'none' takes no require or with-body")
	}
	return nil
}

func (e *EmptyResult) validate() error {
	if len(e.Values) == 0 && e.Check == "" && e.NullAs == nil {
		return errors.New("empty-result needs values, check or null-as")
	}
	if e.Uncertain && len(e.Values) == 0 && e.Check == "" {
		return errors.New("empty-result.uncertain needs values or check")
	}
	for _, value := range e.Values {
		if !json.Valid(value) {
			return fmt.Errorf("empty-result.values has invalid JSON - %s", value)
		}
	}
	if e.Check != "" {
		if err := checkEnum("empty-result.check", e.Check, emptyResultChecks); err != nil {
			return err
		}
	}
	if e.NullAs != nil && (!json.Valid(e.NullAs) || isJSONNull(e.NullAs)) {
		return fmt.Errorf("empty-result.null-as must be a non-null JSON value - %s", e.NullAs)
	}
	return nil
}

func (m *MissingBlock) validate() error {
	kinds := 0
	for _, set := range []bool{m.Result != nil, m.Error != nil, m.Body != nil, m.Handler != ""} {
		if set {
			kinds++
		}
	}
	if kinds != 1 {
		return errors.New("missing-block must set exactly one of result, error, body or handler")
	}
	if m.HTTPStatus != 0 && m.Body == nil {
		return errors.New("missing-block.http-status is only used with body")
	}
	if m.HTTPStatus != 0 && (m.HTTPStatus < 100 || m.HTTPStatus > 599) {
		return fmt.Errorf("missing-block.http-status out of range - %d", m.HTTPStatus)
	}
	if m.Result != nil && !json.Valid(m.Result) {
		return fmt.Errorf("missing-block.result has invalid JSON - %s", m.Result)
	}
	if m.Body != nil && !json.Valid(m.Body) {
		return fmt.Errorf("missing-block.body has invalid JSON - %s", m.Body)
	}
	if m.Error != nil && (m.Error.Code == 0 || m.Error.Message == "") {
		return errors.New("missing-block.error needs a non-zero code and a message")
	}
	if m.AnyHeight && m.Handler != "" {
		return errors.New("missing-block.any-height is not used with handler")
	}
	if m.Handler != "" {
		return checkEnum("missing-block.handler", m.Handler, missingBlockHandler)
	}
	return nil
}

func (f *Fixes) validate() error {
	if err := checkEnumList("fixes.request", f.Request, requestFixes); err != nil {
		return err
	}
	return checkEnumList("fixes.response", f.Response, responseFixes)
}

// validateExtensions checks the settings dproxy and nodecore read beyond the
// transport ones. Each check stays within one declaration.
func (m *MethodSettings) validateExtensions() error {
	if m.Bound != nil {
		if err := m.Bound.validate(); err != nil {
			return err
		}
	}
	if m.EmptyResult != nil {
		if err := m.EmptyResult.validate(); err != nil {
			return err
		}
	}
	if m.MissingBlock != nil {
		if err := m.MissingBlock.validate(); err != nil {
			return err
		}
	}
	if m.LocalResult != nil && !json.Valid(m.LocalResult) {
		return fmt.Errorf("local-result has invalid JSON - %s", m.LocalResult)
	}
	if m.LocalHandler != "" {
		if err := checkEnum("local-handler", m.LocalHandler, localHandlers); err != nil {
			return err
		}
	}
	if m.LocalResult != nil && m.LocalHandler != "" {
		return errors.New("local-result and local-handler are mutually exclusive")
	}
	if err := checkEnumList("tag", m.Tags, methodTags); err != nil {
		return err
	}
	if m.Workload != "" {
		if err := checkEnum("workload", m.Workload, workloads); err != nil {
			return err
		}
	}
	if m.Router != "" {
		if err := checkEnum("router", m.Router, routers); err != nil {
			return err
		}
	}
	if m.Fixes != nil {
		if err := m.Fixes.validate(); err != nil {
			return err
		}
	}
	if m.ResultBlockField != "" {
		if _, err := gojq.Parse(m.ResultBlockField); err != nil {
			return fmt.Errorf("invalid result-block-field - %s", err.Error())
		}
	}
	return nil
}

// validateDefaults checks a spec-level "defaults" object.
func (m *MethodSettings) validateDefaults() error {
	for _, field := range methodSettingsFields {
		if m.has(field.key) && !slices.Contains(defaultableSettings, field.key) {
			return fmt.Errorf("defaults may only set %s, not '%s'", strings.Join(defaultableSettings, ", "), field.key)
		}
	}
	return m.validate()
}

func (s *Subscription) validateExtensions() error {
	if s.IDFormat != "" {
		if err := checkEnum("subscription.id-format", s.IDFormat, subscriptionFormats); err != nil {
			return err
		}
	}
	if (s.IDFormat != "" || s.topics != "") && !s.IsSubscribe {
		return errors.New("subscription topics and id-format need is-subscribe")
	}
	return nil
}

func (p *TagParser) argIndex() (int, bool) {
	match := argIndexPattern.FindStringSubmatch(p.Path)
	if match == nil {
		return 0, false
	}
	index, err := strconv.Atoi(match[1])
	return index, err == nil
}

func isJSONNull(raw json.RawMessage) bool {
	return string(bytes.TrimSpace(raw)) == "null"
}

// compactJSON returns raw in compact form so that consumers can compare bytes.
func compactJSON(raw json.RawMessage) (json.RawMessage, error) {
	if raw == nil {
		return nil, nil
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *Subscription) UnmarshalJSON(data []byte) error {
	type plain Subscription
	var subscription plain
	if err := sonic.Unmarshal(data, &subscription); err != nil {
		return err
	}
	var extra struct {
		Topics []string `json:"topics"`
	}
	if err := sonic.Unmarshal(data, &extra); err != nil {
		return err
	}
	*s = Subscription(subscription)
	for i, topic := range extra.Topics {
		if topic == "" || strings.Contains(topic, topicSeparator) || slices.Contains(extra.Topics[:i], topic) {
			return fmt.Errorf("invalid subscription topic '%s'", topic)
		}
	}
	s.topics = strings.Join(extra.Topics, topicSeparator)
	return nil
}

const topicSeparator = ","

// Topics returns the subscription topics a subscribe method accepts (eth_subscribe "newHeads").
func (s Subscription) Topics() []string {
	if s.topics == "" {
		return nil
	}
	return strings.Split(s.topics, topicSeparator)
}
