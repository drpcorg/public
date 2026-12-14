package specs

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/bytedance/sonic"
	mapset "github.com/deckarep/golang-set/v2"
	"github.com/samber/lo"
)

type MethodSpec struct {
	SpecData    *SpecData `json:"spec"`
	SpecImports []string  `json:"spec-imports"`
	// Defaults are settings every method entry of this file gets unless it sets the key itself.
	Defaults *MethodSettings `json:"defaults"`
	Methods  []*MethodData   `json:"methods"`
}

type SpecData struct {
	Name          string   `json:"name"`
	ApiConnectors []string `json:"api-connectors"`
	Type          string   `json:"type"`

	apiConnectors []ApiConnectorType
	specType      SpecType
}

func (s *SpecData) UnmarshalJSON(bytes []byte) error {
	type specData SpecData

	var raw specData
	if err := sonic.Unmarshal(bytes, &raw); err != nil {
		return err
	}

	*s = SpecData(raw)
	s.apiConnectors = lo.Map(s.ApiConnectors, func(item string, index int) ApiConnectorType {
		return GetApiConnectorType(item)
	})
	s.specType = GetSpecType(s.Type)

	return nil
}

type MethodData struct {
	Name      string          `json:"name"`
	Group     string          `json:"group"`
	Settings  *MethodSettings `json:"settings"`
	TagParser *TagParser      `json:"tag-parser"`
	Enabled   *bool           `json:"enabled"`

	present keySet
}

type MethodSettings struct {
	Cacheable        *bool          `json:"cacheable"`
	EnforceIntegrity bool           `json:"enforce-integrity"`
	Sticky           *Sticky        `json:"sticky"`
	Subscription     *Subscription  `json:"subscription"`
	Local            bool           `json:"local"`
	Dispatch         DispatchPolicy `json:"dispatch"`
	Grpc             *GrpcSettings  `json:"grpc"`

	Bound            *Bound          `json:"bound"`
	EmptyResult      *EmptyResult    `json:"empty-result"`
	MissingBlock     *MissingBlock   `json:"missing-block"`
	LocalResult      json.RawMessage `json:"local-result"`
	LocalHandler     LocalHandler    `json:"local-handler"`
	Tags             []MethodTag     `json:"tags"`
	Workload         Workload        `json:"workload"`
	Router           Router          `json:"router"`
	Fixes            *Fixes          `json:"fixes"`
	StreamResponse   *bool           `json:"stream-response"`
	ResultBlockField string          `json:"result-block-field"`

	present keySet
}

type GrpcSettings struct {
	CallType GrpcCallType `json:"call-type"`
}

type GrpcCallType string

const (
	GrpcCallTypeUnary GrpcCallType = "unary"
	// GrpcCallTypeServerStreamSubscription is an unbounded live stream; a clean
	// end from the node is a failure.
	GrpcCallTypeServerStreamSubscription GrpcCallType = "server-stream-subscription"
	// GrpcCallTypeServerStreamFinite is a bounded stream (a result delivered as
	// several messages); a clean end from the node is normal completion.
	GrpcCallTypeServerStreamFinite GrpcCallType = "server-stream-finite"
)

// IsServerStream reports whether the call type is one of the two
// server-streaming shapes.
func (g GrpcCallType) IsServerStream() bool {
	return g == GrpcCallTypeServerStreamSubscription || g == GrpcCallTypeServerStreamFinite
}

func (m *MethodSettings) isGrpcServerStream() bool {
	return m.Grpc != nil && m.Grpc.CallType.IsServerStream()
}

type DispatchPolicy string

const (
	DispatchDefault      DispatchPolicy = ""
	DispatchBroadcast    DispatchPolicy = "broadcast"
	DispatchMaximumValue DispatchPolicy = "maximum-value"
	DispatchNotNull      DispatchPolicy = "not-null"
)

type Sticky struct {
	SendSticky   bool `json:"send-sticky"`   // to send to the same node
	CreateSticky bool `json:"create-sticky"` // to add an upstream index to the payload
}

type Subscription struct {
	IsSubscribe bool                 `json:"is-subscribe"`
	Type        SubscriptionType     `json:"type"`
	Method      string               `json:"method"`
	UnsubMethod string               `json:"unsubscribe-method"`
	IDFormat    SubscriptionIDFormat `json:"id-format"`

	// topics is joined so that Subscription stays comparable; read it with Topics.
	topics string
}

// SubscriptionType names the wire model of a subscription: how the subscribe
// call is acknowledged, how events are framed and what the unsubscribe method
// takes. Absent in JSON means SubscriptionTypeBase.
type SubscriptionType string

const (
	// SubscriptionTypeBase is the JSON-RPC subscription model (eth_subscribe,
	// Solana and Substrate subscriptions): the ack result is a subscription id,
	// events are notifications named Subscription.Method with
	// params.subscription and params.result, and the unsubscribe method takes
	// the subscription id.
	SubscriptionTypeBase SubscriptionType = "base"
	// SubscriptionTypeChannel is the go-jsonrpc channel model (celestia-node):
	// the ack result is a per-connection channel id, events are xrpc.ch.val
	// notifications with params [channelId, value], the node closes a channel
	// with xrpc.ch.close, and the unsubscribe method (xrpc.cancel) takes the id
	// of the original subscribe request and is never answered.
	SubscriptionTypeChannel SubscriptionType = "channel"
)

func (s SubscriptionType) validate() error {
	switch s {
	case "", SubscriptionTypeBase, SubscriptionTypeChannel:
		return nil
	default:
		return fmt.Errorf("unknown subscription type - %s", s)
	}
}

type ParserReturnType string

const (
	BlockNumberType ParserReturnType = "blockNumber" // hex number or tag (latest, earliest, etc)
	BlockRefType    ParserReturnType = "blockRef"    // hash, hex number or tag (latest, earliest, etc)
	ObjectType      ParserReturnType = "object"      // generic object
	StringType      ParserReturnType = "string"      // string values
	BlockRangeType  ParserReturnType = "blockRange"  // block range (from, to)
	// DecoderType hands the param at Path to a decoder the consumer registers by name; Parse returns nil.
	DecoderType ParserReturnType = "decoder"
)

type TagParser struct {
	ReturnType ParserReturnType `json:"type"`
	Path       string           `json:"path"`
	Decoder    string           `json:"decoder"`
}

func (m *MethodSpec) validate() error {
	if m.SpecData == nil {
		return errors.New("missing spec data")
	}
	if m.SpecData.Name == "" {
		return errors.New("missing spec name")
	}
	if m.SpecData.specType == UnknownSpec {
		return errors.New("unknown spec type")
	}
	if m.SpecData.specType == BundleSpec {
		if len(m.SpecData.ApiConnectors) != 0 {
			return errors.New("bundle spec api connectors must be empty")
		}
		if len(m.Methods) != 0 {
			return errors.New("bundle spec methods must be empty")
		}
		if m.Defaults != nil {
			return errors.New("bundle spec defaults must be empty")
		}
	}
	if m.Defaults != nil {
		if err := m.Defaults.validateDefaults(); err != nil {
			return err
		}
	}
	if m.SpecData.specType == PlainSpec {
		if len(m.SpecData.ApiConnectors) == 0 {
			return errors.New("plain spec api connectors must not be empty")
		}
	}
	return m.validateGrpcMethods()
}

var grpcMethodNamePattern = regexp.MustCompile(`^/(?:[A-Za-z_][A-Za-z0-9_]*\.)+[A-Za-z_][A-Za-z0-9_]*/[A-Za-z_][A-Za-z0-9_]*$`)

func (m *MethodSpec) validateGrpcMethods() error {
	hasGrpcConnector := slices.ContainsFunc(m.SpecData.apiConnectors, IsGrpcApiConnectorType)
	for _, method := range m.Methods {
		if !hasGrpcConnector {
			if method.Settings != nil && method.Settings.Grpc != nil {
				return fmt.Errorf("method '%s' has grpc settings but the spec has no grpc api connector", method.Name)
			}
			continue
		}
		if !grpcMethodNamePattern.MatchString(method.Name) {
			return fmt.Errorf("invalid grpc method name '%s', expected the '/package.Service/Method' shape", method.Name)
		}
	}
	return nil
}

func (m *MethodData) validate() error {
	if m.TagParser != nil {
		if err := m.TagParser.validate(); err != nil {
			return err
		}
	}
	if m.Settings != nil {
		if err := m.Settings.validate(); err != nil {
			return err
		}
	}

	return nil
}

// validateResolved checks a method completed by inheritance. Rules that need
// another setting to be present belong here, not in validate: a
// re-declaration may rely on its import for that setting.
func (m *MethodData) validateResolved() error {
	if err := m.validate(); err != nil {
		return err
	}
	if m.Settings == nil {
		return nil
	}
	if m.Settings.LocalResult != nil && !m.Settings.Local {
		return errors.New("local-result needs local: true")
	}
	if m.Settings.Fixes != nil && slices.Contains(m.Settings.Fixes.Request, RequestFixDefaultBlockTag) {
		if _, ok := m.TagParser.argIndexOrNil(); !ok {
			return errors.New("fix 'default-block-tag' needs a tag-parser with a '.[N]' path")
		}
	}
	return nil
}

func (m *MethodSettings) validate() error {
	if err := m.Dispatch.validate(); err != nil {
		return err
	}
	if m.Dispatch != DispatchDefault {
		if m.Local {
			return errors.New("dispatch cannot be used with local methods")
		}
		if m.Subscription != nil && m.Subscription.IsSubscribe {
			return errors.New("dispatch cannot be used with subscription methods")
		}
		if m.Sticky != nil && (m.Sticky.SendSticky || m.Sticky.CreateSticky) {
			return errors.New("dispatch cannot be used with sticky methods")
		}
	}
	if m.Sticky != nil {
		if m.Sticky.CreateSticky && m.Sticky.SendSticky {
			return errors.New("both 'create-sticky' and 'send-sticky' are enabled")
		}
	}
	if m.Subscription != nil {
		if err := m.Subscription.Type.validate(); err != nil {
			return err
		}
		if err := m.Subscription.validateExtensions(); err != nil {
			return err
		}
	}
	if m.Grpc != nil {
		if err := m.Grpc.CallType.validate(); err != nil {
			return err
		}
		if m.Subscription != nil {
			return errors.New("subscription settings cannot be used with grpc methods, use grpc.call-type instead")
		}
		if m.Grpc.CallType.IsServerStream() {
			if m.Cacheable != nil && *m.Cacheable {
				return errors.New("server-stream methods cannot be cacheable")
			}
			if m.Dispatch != DispatchDefault {
				return errors.New("dispatch cannot be used with server-stream methods")
			}
			if m.Sticky != nil && (m.Sticky.SendSticky || m.Sticky.CreateSticky) {
				return errors.New("sticky cannot be used with server-stream methods")
			}
		}
	}
	return m.validateExtensions()
}

func (g GrpcCallType) validate() error {
	switch g {
	case "", GrpcCallTypeUnary, GrpcCallTypeServerStreamSubscription, GrpcCallTypeServerStreamFinite:
		return nil
	default:
		return fmt.Errorf("unknown grpc call-type - %s", g)
	}
}

func (d DispatchPolicy) validate() error {
	switch d {
	case DispatchDefault, DispatchBroadcast, DispatchMaximumValue, DispatchNotNull:
		return nil
	default:
		return fmt.Errorf("unknown dispatch policy - %s", d)
	}
}

func (p *TagParser) validate() error {
	if p.ReturnType == DecoderType {
		if !decoderNamePattern.MatchString(p.Decoder) {
			return fmt.Errorf("tag-parser decoder must be a lower-case dash-separated name - '%s'", p.Decoder)
		}
		return nil
	}
	if p.Path == "" {
		return errors.New("empty tag-parser path")
	}
	if err := p.ReturnType.validate(); err != nil {
		return err
	}
	if p.Decoder != "" {
		return errors.New("tag-parser decoder needs type 'decoder'")
	}

	return nil
}

func (p *TagParser) argIndexOrNil() (int, bool) {
	if p == nil {
		return 0, false
	}
	return p.argIndex()
}

func (p ParserReturnType) validate() error {
	switch p {
	case BlockRefType, BlockNumberType, StringType, ObjectType, BlockRangeType:
	default:
		return fmt.Errorf("wrong return type of tag-parser - %s", p)
	}
	return nil
}

type SpecType int

const (
	UnknownSpec SpecType = iota
	BundleSpec
	PlainSpec
)

var specTypes = map[string]SpecType{
	"bundle": BundleSpec,
	"plain":  PlainSpec,
}

func GetSpecType(name string) SpecType {
	specType, ok := specTypes[name]
	if !ok {
		return UnknownSpec
	}
	return specType
}

type ApiConnectorType int

// The declaration order is significant: GetBestConnector picks the lowest
// value in default mode ("simplest") and the highest in strict mode ("most
// capable"), and that choice becomes both the head connector and the
// internal-request connector.
const (
	UnknownType ApiConnectorType = iota
	JsonRpcConnector
	TendermintConnector // Tendermint/CometBFT RPC - the same methods over JSON-RPC (POST /) and URI calls (GET /<method>)
	RestConnector
	RestIndexer // a self-contained indexer REST API next to the node API (e.g. the TON v3 indexer); a plain type - may be an upstream's only connector
	GrpcConnector
	WebsocketConnector
	RestAdditional // is used for connectors that provide extra REST methods, but they can't be used for chain-specific
	GrpcAdditional // the gRPC twin of RestAdditional: a second gRPC endpoint on the same upstream (e.g. java-tron's solidity port)
)

func (a ApiConnectorType) String() string {
	switch a {
	case JsonRpcConnector:
		return "json-rpc"
	case RestConnector:
		return "rest"
	case GrpcConnector:
		return "grpc"
	case WebsocketConnector:
		return "websocket"
	case UnknownType:
		return "unknown"
	case RestIndexer:
		return "rest-indexer"
	case RestAdditional:
		return "rest-additional"
	case GrpcAdditional:
		return "grpc-additional"
	case TendermintConnector:
		return "tendermint"
	}
	return ""
}

var apiConnectors = map[string]ApiConnectorType{
	"json-rpc":        JsonRpcConnector,
	"tendermint":      TendermintConnector,
	"rest":            RestConnector,
	"grpc":            GrpcConnector,
	"websocket":       WebsocketConnector,
	"rest-indexer":    RestIndexer,
	"rest-additional": RestAdditional,
	"grpc-additional": GrpcAdditional,
}
var plainApiConnectorTypes = []ApiConnectorType{
	JsonRpcConnector,
	TendermintConnector,
	RestConnector,
	GrpcConnector,
	WebsocketConnector,
	RestIndexer,
}

var additionalApiConnectors = mapset.NewThreadUnsafeSet[ApiConnectorType](RestAdditional, GrpcAdditional)

// grpcApiConnectors is every connector whose methods are gRPC methods:
// '/package.Service/Method' names, grpc settings, reflection. Anything in the
// loader that keys on "is this gRPC" must use this set, not GrpcConnector alone.
var grpcApiConnectors = mapset.NewThreadUnsafeSet[ApiConnectorType](GrpcConnector, GrpcAdditional)

func IsAdditionalApiConnectorType(apiConnectorType ApiConnectorType) bool {
	return additionalApiConnectors.Contains(apiConnectorType)
}

// IsGrpcApiConnectorType reports whether methods of this connector are gRPC
// methods, whichever port they are served on.
func IsGrpcApiConnectorType(apiConnectorType ApiConnectorType) bool {
	return grpcApiConnectors.Contains(apiConnectorType)
}

func GetPlainApiConnectorType() []ApiConnectorType {
	return slices.Clone(plainApiConnectorTypes)
}

func GetApiConnectorType(name string) ApiConnectorType {
	connector, ok := apiConnectors[name]
	if !ok {
		return UnknownType
	}
	return connector
}

func ValidateApiConnectorType(connectorName string) error {
	_, ok := apiConnectors[connectorName]
	if !ok {
		return fmt.Errorf("invalid connector type - '%s'", connectorName)
	}
	return nil
}
