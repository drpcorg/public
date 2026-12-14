package specs_test

import (
	"fmt"
	"testing"

	"github.com/drpcorg/public"
	"github.com/drpcorg/public/pkg/methods"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

type chainSpecRefs struct {
	MethodSpec       string   `yaml:"method-spec"`
	ExtraMethodSpecs []string `yaml:"extra-method-specs"`
}

type chainsFile struct {
	ChainSettings struct {
		Default   chainSpecRefs `yaml:"default"`
		Protocols []struct {
			ID       string        `yaml:"id"`
			Settings chainSpecRefs `yaml:"settings"`
			Chains   []struct {
				chainSpecRefs `yaml:",inline"`
				ShortNames    []string      `yaml:"short-names"`
				Settings      chainSpecRefs `yaml:"settings"`
			} `yaml:"chains"`
		} `yaml:"protocols"`
	} `yaml:"chain-settings"`
}

// methodSpecRefs maps every spec name chains.yaml references to where it is referenced.
func methodSpecRefs(t *testing.T, data []byte) map[string][]string {
	t.Helper()
	var chains chainsFile
	require.NoError(t, yaml.Unmarshal(data, &chains))

	refs := map[string][]string{}
	add := func(where string, specRefs chainSpecRefs) {
		if specRefs.MethodSpec != "" {
			refs[specRefs.MethodSpec] = append(refs[specRefs.MethodSpec], where+" method-spec")
		}
		for _, name := range specRefs.ExtraMethodSpecs {
			refs[name] = append(refs[name], where+" extra-method-specs")
		}
	}
	add("default settings", chains.ChainSettings.Default)
	for _, protocol := range chains.ChainSettings.Protocols {
		add(fmt.Sprintf("protocol %s settings", protocol.ID), protocol.Settings)
		for _, chain := range protocol.Chains {
			where := fmt.Sprintf("chain %s", chain.ShortNames)
			add(where, chain.chainSpecRefs)
			add(where+" settings", chain.Settings)
		}
	}
	return refs
}

func TestChainsReferenceExistingMethodSpecs(t *testing.T) {
	require.NoError(t, specs.NewMethodSpecLoader().Load())

	refs := methodSpecRefs(t, public.GetChainConfig())
	require.NotEmpty(t, refs)
	for name, where := range refs {
		assert.NotNil(t, specs.GetSpecMethodsByConnectors(name, nil), "unknown method spec %q referenced by %v", name, where)
	}
}

func TestMethodSpecRefsCoverEveryPlace(t *testing.T) {
	data := []byte(`
chain-settings:
  default:
    extra-method-specs: [a]
  protocols:
    - id: p
      settings:
        method-spec: b
        extra-method-specs: [c]
      chains:
        - short-names: [x]
          method-spec: d
          extra-method-specs: [e]
          settings:
            method-spec: f
            extra-method-specs: [g]
`)
	refs := methodSpecRefs(t, data)
	assert.ElementsMatch(t, []string{"a", "b", "c", "d", "e", "f", "g"}, keys(refs))
	assert.Equal(t, []string{"chain [x] extra-method-specs"}, refs["e"])
}

func keys(m map[string][]string) []string {
	result := make([]string, 0, len(m))
	for key := range m {
		result = append(result, key)
	}
	return result
}
