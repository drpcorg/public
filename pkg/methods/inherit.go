package specs

import (
	"encoding/json"
	"reflect"
	"strings"

	"github.com/bytedance/sonic"
)

// keySet holds the JSON keys a spec entry declared. A nil set means the value
// was built in Go, and then a non-zero field counts as declared.
type keySet map[string]struct{}

func decodeKeys(data []byte) (keySet, error) {
	var raw map[string]json.RawMessage
	if err := sonic.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	keys := make(keySet, len(raw))
	for key := range raw {
		keys[key] = struct{}{}
	}
	return keys, nil
}

type jsonField struct {
	key   string
	index int
}

var methodSettingsFields = jsonFields(reflect.TypeFor[MethodSettings]())

func jsonFields(t reflect.Type) []jsonField {
	var fields []jsonField
	for i := range t.NumField() {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		key, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if key == "" || key == "-" {
			continue
		}
		fields = append(fields, jsonField{key: key, index: i})
	}
	return fields
}

func (m *MethodData) UnmarshalJSON(data []byte) error {
	type plain MethodData
	var method plain
	if err := sonic.Unmarshal(data, &method); err != nil {
		return err
	}
	keys, err := decodeKeys(data)
	if err != nil {
		return err
	}
	*m = MethodData(method)
	m.present = keys
	return nil
}

func (m *MethodSettings) UnmarshalJSON(data []byte) error {
	type plain MethodSettings
	var settings plain
	if err := sonic.Unmarshal(data, &settings); err != nil {
		return err
	}
	keys, err := decodeKeys(data)
	if err != nil {
		return err
	}
	*m = MethodSettings(settings)
	m.present = keys
	// null clears an inherited value, so a null local result reads as absent.
	if isJSONNull(m.LocalResult) {
		m.LocalResult = nil
	}
	return nil
}

func (m *MethodData) has(key string) bool {
	if m == nil {
		return false
	}
	if m.present != nil {
		_, ok := m.present[key]
		return ok
	}
	switch key {
	case "group":
		return m.Group != ""
	case "tag-parser":
		return m.TagParser != nil
	}
	return false
}

func (m *MethodSettings) has(key string) bool {
	if m == nil {
		return false
	}
	if m.present != nil {
		_, ok := m.present[key]
		return ok
	}
	for _, field := range methodSettingsFields {
		if field.key == key {
			return !reflect.ValueOf(m).Elem().Field(field.index).IsZero()
		}
	}
	return false
}

// inherit returns the declaration m completed with what parent declares and m
// does not. It returns m itself when nothing is inherited.
func (m *MethodData) inherit(parent *MethodData) *MethodData {
	inheritGroup := !m.has("group") && parent.has("group")
	inheritParser := !m.has("tag-parser") && parent.has("tag-parser")
	var parentSettings *MethodSettings
	if parent != nil {
		parentSettings = parent.Settings
	}
	settings := m.Settings.inherit(parentSettings)
	if !inheritGroup && !inheritParser && settings == m.Settings {
		return m
	}

	result := &MethodData{
		Name:      m.Name,
		Group:     m.Group,
		Settings:  settings,
		TagParser: m.TagParser,
		Enabled:   m.Enabled,
		present:   keySet{},
	}
	for _, key := range []string{"group", "tag-parser"} {
		if m.has(key) || parent.has(key) {
			result.present[key] = struct{}{}
		}
	}
	if inheritGroup {
		result.Group = parent.Group
	}
	if inheritParser {
		result.TagParser = parent.TagParser
	}
	return result
}

// inherit applies the same rule per settings key: a declared key wins, even
// when its value is null, false or empty; an absent key comes from parent.
func (m *MethodSettings) inherit(parent *MethodSettings) *MethodSettings {
	var inherited []jsonField
	for _, field := range methodSettingsFields {
		if !m.has(field.key) && parent.has(field.key) {
			inherited = append(inherited, field)
		}
	}
	if len(inherited) == 0 {
		return m
	}

	result := &MethodSettings{}
	if m != nil {
		*result = *m
	}
	result.present = keySet{}
	for _, field := range methodSettingsFields {
		if m.has(field.key) {
			result.present[field.key] = struct{}{}
		}
	}
	dst := reflect.ValueOf(result).Elem()
	src := reflect.ValueOf(parent).Elem()
	for _, field := range inherited {
		dst.Field(field.index).Set(src.Field(field.index))
		result.present[field.key] = struct{}{}
	}
	return result
}

// withDefaults returns a copy with the load-time defaults filled in; the
// declaration itself stays untouched so that inheritance can tell absent
// keys from defaulted ones.
func (m *MethodData) withDefaults() *MethodData {
	result := *m
	if result.Group == "" {
		result.Group = "common"
	}
	if result.Enabled == nil {
		result.Enabled = new(true)
	}
	settings := MethodSettings{}
	if m.Settings != nil {
		settings = *m.Settings
	}
	if settings.Grpc != nil && settings.Grpc.CallType == "" {
		grpc := *settings.Grpc
		grpc.CallType = GrpcCallTypeUnary
		settings.Grpc = &grpc
	}
	if settings.Cacheable == nil {
		settings.Cacheable = new(!settings.isGrpcServerStream())
	}
	result.Settings = &settings
	return &result
}
