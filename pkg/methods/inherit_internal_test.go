package specs

import (
	"reflect"
	"testing"

	"github.com/bytedance/sonic"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every exported settings field takes part in inheritance; a field without a
// json key would silently never be inherited.
func TestMethodSettingsFieldsCoverEveryExportedField(t *testing.T) {
	typ := reflect.TypeFor[MethodSettings]()
	exported := 0
	for i := range typ.NumField() {
		if typ.Field(i).IsExported() {
			exported++
		}
	}
	assert.Len(t, methodSettingsFields, exported)
}

func TestMethodSettingsInheritTakesEveryAbsentField(t *testing.T) {
	parent := nonZeroSettings(t)
	child := &MethodSettings{present: keySet{}}

	inherited := child.inherit(parent)

	parentValue := reflect.ValueOf(parent).Elem()
	inheritedValue := reflect.ValueOf(inherited).Elem()
	for _, field := range methodSettingsFields {
		assert.Equal(t, parentValue.Field(field.index).Interface(), inheritedValue.Field(field.index).Interface(), field.key)
		assert.True(t, inherited.has(field.key), field.key)
	}
}

func TestMethodSettingsInheritKeepsEveryDeclaredField(t *testing.T) {
	parent := nonZeroSettings(t)
	// Declared with zero values: false, "", null and [] all override.
	declared := keySet{}
	for _, field := range methodSettingsFields {
		declared[field.key] = struct{}{}
	}
	child := &MethodSettings{present: declared}

	inherited := child.inherit(parent)

	assert.Same(t, child, inherited)
	value := reflect.ValueOf(inherited).Elem()
	for _, field := range methodSettingsFields {
		assert.True(t, value.Field(field.index).IsZero(), field.key)
	}
}

func TestMethodSettingsPresenceComesFromJsonKeys(t *testing.T) {
	var settings MethodSettings
	require.NoError(t, sonic.Unmarshal([]byte(`{"local": false, "sticky": null}`), &settings))

	assert.True(t, settings.has("local"))
	assert.True(t, settings.has("sticky"))
	assert.False(t, settings.has("cacheable"))

	built := &MethodSettings{Local: true}
	assert.True(t, built.has("local"), "settings built in Go count non-zero fields as declared")
	assert.False(t, built.has("enforce-integrity"))
}

func TestMethodDataInheritReturnsDeclarationWhenNothingIsInherited(t *testing.T) {
	var own, parent MethodData
	require.NoError(t, sonic.Unmarshal([]byte(`{"name": "m", "group": "trace", "tag-parser": null, "settings": {"cacheable": true}}`), &own))
	require.NoError(t, sonic.Unmarshal([]byte(`{"name": "m", "group": "debug", "tag-parser": {"type": "string", "path": ".[0]"}, "settings": {"cacheable": false}}`), &parent))

	assert.Same(t, &own, own.inherit(&parent))
}

func nonZeroSettings(t *testing.T) *MethodSettings {
	t.Helper()
	settings := &MethodSettings{}
	value := reflect.ValueOf(settings).Elem()
	for _, field := range methodSettingsFields {
		setNonZero(t, value.Field(field.index))
	}
	return settings
}

func setNonZero(t *testing.T, v reflect.Value) {
	t.Helper()
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
	case reflect.Bool:
		v.SetBool(true)
	case reflect.String:
		v.SetString("x")
	case reflect.Int, reflect.Int64:
		v.SetInt(1)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
	default:
		t.Fatalf("no non-zero value for kind %s", v.Kind())
	}
}
