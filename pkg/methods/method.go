package specs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/bytedance/sonic"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/itchyny/gojq"
	"github.com/rs/zerolog"
	"github.com/samber/lo"
)

const newValue = "$newValue"

type Method struct {
	Name  string
	Group string

	Subscription      *Subscription
	sticky            *Sticky
	apiConnectorTypes []ApiConnectorType

	parser       *jqParser
	modifyParser *modifyJqParser

	enabled          bool
	cacheable        bool
	enforceIntegrity bool
	local            bool
	dispatch         DispatchPolicy
	grpcCallType     GrpcCallType

	tagParser        *TagParser
	bound            *Bound
	emptyResult      *EmptyResult
	missingBlock     *MissingBlock
	localResult      json.RawMessage
	localHandler     LocalHandler
	tags             []MethodTag
	workload         Workload
	router           Router
	fixes            Fixes
	streamResponse   *bool
	resultBlockField string

	// own is the entry as declared, data is own completed by inheritance.
	own  *MethodData
	data *MethodData
}

type jqParser struct {
	returnType ParserReturnType
	query      *gojq.Query
}

type modifyJqParser struct {
	code *gojq.Code
}

func DefaultMethod(name string) *Method {
	return &Method{
		Name:    name,
		enabled: true,
	}
}

func DefaultMethodWithConnectorTypes(name string, apiConnectorTypes []ApiConnectorType) *Method {
	return &Method{
		Name:              name,
		enabled:           true,
		apiConnectorTypes: apiConnectorTypes,
	}
}

func MethodWithSettings(name string, apiConnectorTypes []ApiConnectorType, settings *MethodSettings, tagParser *TagParser) *Method {
	methodData := &MethodData{
		Name:      name,
		Enabled:   new(true),
		Settings:  settings,
		TagParser: tagParser,
	}

	method, err := fromMethodData(methodData, apiConnectorTypes)
	if err != nil {
		return nil
	}
	return method
}

func (m *Method) IsCacheable() bool {
	return m.cacheable
}

func (m *Method) ShouldEnforceIntegrity() bool {
	return m.enforceIntegrity
}

func (m *Method) Enabled() bool {
	return m.enabled
}

func (m *Method) IsLocal() bool {
	return m.local
}

func (m *Method) DispatchPolicy() DispatchPolicy {
	return m.dispatch
}

func (m *Method) IsBroadcastDispatch() bool {
	return m.dispatch == DispatchBroadcast
}

func (m *Method) IsMaximumValueDispatch() bool {
	return m.dispatch == DispatchMaximumValue
}

func (m *Method) IsNotNullDispatch() bool {
	return m.dispatch == DispatchNotNull
}

func (m *Method) GetApiConnectorTypes() []ApiConnectorType {
	return slices.Clone(m.apiConnectorTypes)
}

func (m *Method) IsStickySend() bool {
	if m.sticky == nil {
		return false
	}
	return m.sticky.SendSticky
}

func (m *Method) IsStickyCreate() bool {
	if m.sticky == nil {
		return false
	}
	return m.sticky.CreateSticky
}

// IsSubscribe reports whether the method is answered by a stream of frames
// from one upstream: a JSON-RPC subscription, or either gRPC server-stream
// shape. Both gRPC shapes take the subscription path through the flow (no
// retries/hedges, SubscriptionRequestProcessor); only a clean EOF is read
// differently, by GrpcCallType.
func (m *Method) IsSubscribe() bool {
	if m.grpcCallType.IsServerStream() {
		return true
	}
	if m.Subscription == nil {
		return false
	}
	return m.Subscription.IsSubscribe
}

// GrpcCallType is meaningful only for methods of grpc specs; absent settings
// mean a unary call.
func (m *Method) GrpcCallType() GrpcCallType {
	if m.grpcCallType == "" {
		return GrpcCallTypeUnary
	}
	return m.grpcCallType
}

// TagParserType is "" when the method has no tag-parser.
func (m *Method) TagParserType() ParserReturnType {
	if m.tagParser == nil {
		return ""
	}
	return m.tagParser.ReturnType
}

func (m *Method) TagParserPath() string {
	if m.tagParser == nil {
		return ""
	}
	return m.tagParser.Path
}

// TagDecoder names the consumer decoder of a "decoder" tag-parser.
func (m *Method) TagDecoder() string {
	if m.tagParser == nil {
		return ""
	}
	return m.tagParser.Decoder
}

// TagParserArgIndex returns N when the tag-parser path is ".[N]".
func (m *Method) TagParserArgIndex() (int, bool) {
	return m.tagParser.argIndexOrNil()
}

// Bound reports the bound check; Require is never empty except for type none.
func (m *Method) Bound() (Bound, bool) {
	if m.bound == nil {
		return Bound{}, false
	}
	return *m.bound, true
}

// EmptyResult values are compacted JSON and must not be modified.
func (m *Method) EmptyResult() (EmptyResult, bool) {
	if m.emptyResult == nil {
		return EmptyResult{}, false
	}
	return *m.emptyResult, true
}

// MissingBlock result and body are compacted JSON and must not be modified.
func (m *Method) MissingBlock() (MissingBlock, bool) {
	if m.missingBlock == nil {
		return MissingBlock{}, false
	}
	return *m.missingBlock, true
}

// LocalResult is the compacted static result of a local method.
func (m *Method) LocalResult() (json.RawMessage, bool) {
	if m.localResult == nil {
		return nil, false
	}
	return slices.Clone(m.localResult), true
}

func (m *Method) LocalHandler() LocalHandler {
	return m.localHandler
}

func (m *Method) Tags() []MethodTag {
	return slices.Clone(m.tags)
}

func (m *Method) HasTag(tag MethodTag) bool {
	return slices.Contains(m.tags, tag)
}

func (m *Method) Workload() Workload {
	return m.workload
}

func (m *Method) Router() Router {
	return m.router
}

func (m *Method) Fixes() Fixes {
	return Fixes{Request: slices.Clone(m.fixes.Request), Response: slices.Clone(m.fixes.Response)}
}

func (m *Method) HasRequestFix(fix RequestFix) bool {
	return slices.Contains(m.fixes.Request, fix)
}

func (m *Method) HasResponseFix(fix ResponseFix) bool {
	return slices.Contains(m.fixes.Response, fix)
}

// StreamResponse reports the stream-response setting and whether the spec sets it.
func (m *Method) StreamResponse() (stream bool, ok bool) {
	if m.streamResponse == nil {
		return false, false
	}
	return *m.streamResponse, true
}

// ResultBlockField is a gojq path to the block number in the result.
func (m *Method) ResultBlockField() string {
	return m.resultBlockField
}

func fromMethodData(methodData *MethodData, apiConnectorTypes []ApiConnectorType) (*Method, error) {
	var parser *jqParser
	if methodData.TagParser != nil && methodData.TagParser.Path != "" {
		jqQuery, err := gojq.Parse(methodData.TagParser.Path)
		if err != nil {
			return nil, fmt.Errorf("couldn't parse a jq path of method %s - %s", methodData.Name, err.Error())
		}
		parser = &jqParser{
			returnType: methodData.TagParser.ReturnType,
			query:      jqQuery,
		}
	}

	var sub *Subscription
	var sticky *Sticky
	var modifyParser *modifyJqParser
	cacheable := true
	local := false
	enforceIntegrity := false
	dispatch := DispatchDefault
	var grpcCallType GrpcCallType
	if methodData.Settings != nil {
		if methodData.Settings.Cacheable != nil {
			cacheable = *methodData.Settings.Cacheable
		}
		if methodData.Settings.Subscription != nil {
			sub = new(*methodData.Settings.Subscription)
			if sub.Type == "" {
				sub.Type = SubscriptionTypeBase
			}
		}
		enforceIntegrity = methodData.Settings.EnforceIntegrity
		local = methodData.Settings.Local
		dispatch = methodData.Settings.Dispatch
		if methodData.Settings.Grpc != nil {
			grpcCallType = methodData.Settings.Grpc.CallType
		}
		if methodData.Settings.Sticky != nil {
			sticky = methodData.Settings.Sticky
			if methodData.Settings.Sticky.SendSticky && methodData.TagParser != nil && methodData.TagParser.Path != "" {
				query := fmt.Sprintf("%s = %s", methodData.TagParser.Path, newValue)
				jqQuery, err := gojq.Parse(query)
				if err != nil {
					return nil, fmt.Errorf("cound't create a modify parser query for method %s, error - %s", methodData.Name, err.Error())
				}
				code, err := gojq.Compile(jqQuery, gojq.WithVariables([]string{newValue}))
				if err != nil {
					return nil, fmt.Errorf("cound't create a modify parser query for method %s, error - %s", methodData.Name, err.Error())
				}
				modifyParser = &modifyJqParser{
					code: code,
				}
			}
		}
	}

	method := &Method{
		own:               methodData,
		data:              methodData,
		enabled:           lo.Ternary(methodData.Enabled == nil, true, *methodData.Enabled),
		cacheable:         cacheable,
		local:             local,
		enforceIntegrity:  enforceIntegrity,
		dispatch:          dispatch,
		grpcCallType:      grpcCallType,
		Name:              methodData.Name,
		Group:             methodData.Group,
		parser:            parser,
		modifyParser:      modifyParser,
		sticky:            sticky,
		Subscription:      sub,
		apiConnectorTypes: apiConnectorTypes,
	}
	if methodData.TagParser != nil {
		method.tagParser = new(*methodData.TagParser)
	}
	if methodData.Settings != nil {
		if err := method.setExtensions(methodData.Settings); err != nil {
			return nil, fmt.Errorf("method %s - %s", methodData.Name, err.Error())
		}
	}
	return method, nil
}

func (m *Method) setExtensions(settings *MethodSettings) error {
	var err error
	if settings.Bound != nil {
		m.bound = new(*settings.Bound)
		if m.bound.Require == "" && m.bound.Type != BoundTypeNone {
			m.bound.Require = BoundRequireHeight
		}
	}
	if settings.EmptyResult != nil {
		emptyResult := *settings.EmptyResult
		emptyResult.Values = make([]json.RawMessage, len(settings.EmptyResult.Values))
		for i, value := range settings.EmptyResult.Values {
			if emptyResult.Values[i], err = compactJSON(value); err != nil {
				return err
			}
		}
		if emptyResult.NullAs, err = compactJSON(emptyResult.NullAs); err != nil {
			return err
		}
		m.emptyResult = &emptyResult
	}
	if settings.MissingBlock != nil {
		missingBlock := *settings.MissingBlock
		if missingBlock.Result, err = compactJSON(missingBlock.Result); err != nil {
			return err
		}
		if missingBlock.Body, err = compactJSON(missingBlock.Body); err != nil {
			return err
		}
		if missingBlock.Error != nil {
			missingBlock.Error = new(*missingBlock.Error)
		}
		m.missingBlock = &missingBlock
	}
	if m.localResult, err = compactJSON(settings.LocalResult); err != nil {
		return err
	}
	m.localHandler = settings.LocalHandler
	m.tags = slices.Clone(settings.Tags)
	m.workload = settings.Workload
	m.router = settings.Router
	if settings.Fixes != nil {
		m.fixes = Fixes{Request: slices.Clone(settings.Fixes.Request), Response: slices.Clone(settings.Fixes.Response)}
	}
	if settings.StreamResponse != nil {
		m.streamResponse = new(*settings.StreamResponse)
	}
	m.resultBlockField = settings.ResultBlockField
	return nil
}

// newSpecMethod builds a loaded method: data with defaults is compiled, own is
// kept for later inheritance.
func newSpecMethod(own, data *MethodData, apiConnectorTypes []ApiConnectorType) (*Method, error) {
	method, err := fromMethodData(data.withDefaults(), apiConnectorTypes)
	if err != nil {
		return nil, err
	}
	method.own = own
	method.data = data
	return method, nil
}

// inheritFrom rebuilds m from its own declaration completed by parent.
func (m *Method) inheritFrom(parent *Method) (*Method, error) {
	if m.own == nil || parent == nil || parent.data == nil {
		return m, nil
	}
	data := m.own.inherit(parent.data)
	if data == m.data {
		return m, nil
	}
	return newSpecMethod(m.own, data, m.apiConnectorTypes)
}

type MethodParam interface {
	param()
}

type BlockNumberParam struct { // hex number or tag
	BlockNumber rpc.BlockNumber
}

func (b *BlockNumberParam) param() {
}

type BlockRangeParam struct { // hex number or tag
	From *rpc.BlockNumber
	To   *rpc.BlockNumber
}

func (b *BlockRangeParam) param() {
}

type HashTagParam struct { // hash
	Hash string
}

func (b *HashTagParam) param() {
}

type StringParam struct { // any string value
	Value string
}

func (s *StringParam) param() {}

func (m *Method) Modify(ctx context.Context, data any, newV any) []byte {
	if m.modifyParser == nil {
		return nil
	}
	log := zerolog.Ctx(ctx)
	iter := m.modifyParser.code.Run(data, newV)
	modifiedValue, err := m.jqParse(iter)
	if err != nil {
		log.Error().Err(err).Msgf("couldn't parse tag of method %s", m.Name)
		return nil
	}
	modifiedData, err := sonic.Marshal(modifiedValue)
	if err != nil {
		log.Error().Err(err).Msgf("couldn't marshall a modified body %v of method %s", modifiedValue, m.Name)
		return nil
	}
	return modifiedData
}

func parseTag(ctx context.Context, name string, returnType ParserReturnType, paramAny any) MethodParam {
	log := zerolog.Ctx(ctx)
	switch param := paramAny.(type) {
	case string:
		if returnType == BlockNumberType && isHexNumberOrTag(param) {
			var num rpc.BlockNumber
			err := sonic.Unmarshal([]byte(fmt.Sprintf(`"%s"`, param)), &num)
			if err != nil {
				log.Error().Err(err).Msgf("couldn't parse tag of method to BlockNumber %s", name)
				return nil
			}
			return &BlockNumberParam{BlockNumber: num}
		} else if returnType == BlockRefType {
			var blockNumberOrHash rpc.BlockNumberOrHash
			err := sonic.Unmarshal([]byte(fmt.Sprintf(`"%s"`, param)), &blockNumberOrHash)
			if err != nil {
				log.Error().Err(err).Msgf("couldn't parse tag of method to BlockNumberOrHash %s", name)
				return nil
			}
			if blockNumberOrHash.BlockHash != nil {
				return &HashTagParam{Hash: blockNumberOrHash.BlockHash.String()}
			} else if blockNumberOrHash.BlockNumber != nil {
				return &BlockNumberParam{BlockNumber: *blockNumberOrHash.BlockNumber}
			}
		} else if returnType == StringType {
			return &StringParam{Value: param}
		}
		return nil
	case map[string]any:
		if returnType != BlockRangeType {
			log.Warn().Msgf("wrong return type of tag-parser - %s, expected - %s", returnType, BlockRangeType)
			return nil
		}
		var from *rpc.BlockNumber
		var to *rpc.BlockNumber
		if param["from"] != nil {
			err := sonic.Unmarshal([]byte(fmt.Sprintf(`"%s"`, param["from"])), &from)
			if err != nil {
				log.Error().Err(err).Msgf("couldn't parse tag of method to BlockNumber %s", name)
				return nil
			}
		}
		if param["to"] != nil {
			err := sonic.Unmarshal([]byte(fmt.Sprintf(`"%s"`, param["to"])), &to)
			if err != nil {
				log.Error().Err(err).Msgf("couldn't parse tag of method to BlockNumber %s", name)
				return nil
			}
		}
		return &BlockRangeParam{From: from, To: to}
	}
	return nil
}

func (m *Method) Parse(ctx context.Context, data any) MethodParam {
	if m.parser == nil || m.parser.returnType == DecoderType {
		return nil
	}
	log := zerolog.Ctx(ctx)
	iter := m.parser.query.Run(data)
	methodParam, err := m.jqParse(iter)
	if err != nil {
		log.Error().Err(err).Msgf("couldn't parse tag of method %s", m.Name)
		return nil
	}
	switch param := methodParam.(type) {
	case string:
		return parseTag(ctx, m.Name, m.parser.returnType, param)
	case map[string]any:
		if m.parser.returnType != ObjectType {
			return nil
		}
		for key, value := range param {
			tp := ParserReturnType(key)
			if tp.validate() != nil {
				panic(fmt.Sprintf("wrong return type of tag-parser - %s", tp))
			}
			return parseTag(ctx, m.Name, tp, value)
		}
	}

	return nil
}

func (m *Method) jqParse(iter gojq.Iter) (any, error) {
	for {
		param, ok := iter.Next()
		if !ok {
			break
		}
		if err, ok := param.(error); ok {
			if err != nil {
				return nil, err
			}
		} else {
			return param, nil
		}
	}
	return nil, errors.New("no parsed value")
}

func isHexNumberOrTag(param string) bool {
	return strings.HasPrefix(param, "0x") || isBlockTag(param)
}

func isBlockTag(param string) bool {
	switch param {
	case "latest", "earliest", "pending", "finalized", "safe":
		return true
	default:
		return false
	}
}

func IsBlockTagNumber(num rpc.BlockNumber) bool {
	switch num {
	case rpc.SafeBlockNumber, rpc.LatestBlockNumber, rpc.PendingBlockNumber, rpc.FinalizedBlockNumber, rpc.EarliestBlockNumber:
		return true
	default:
		return false
	}
}
