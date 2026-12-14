package specs

import (
	"fmt"
	"maps"
	"slices"
)

type methodGroups struct {
	byGroup map[string]map[string]*Method
}

func newMethodGroupsFromSpec(spec *MethodSpec, connectorTypes []ApiConnectorType, removeDisabled bool) (*methodGroups, error) {
	methods := newMethodGroups()

	for _, methodData := range spec.Methods {
		if removeDisabled && methodData.Enabled != nil && !*methodData.Enabled {
			continue
		}

		method, err := newSpecMethod(methodData, methodData, connectorTypes)
		if err != nil {
			return nil, err
		}

		methods.add(method.Group, method)
	}

	return methods, nil
}

func newMethodGroups() *methodGroups {
	return &methodGroups{
		byGroup: map[string]map[string]*Method{
			DefaultMethodGroup: {},
			SubMethodGroup:     {},
		},
	}
}

func (m *methodGroups) add(group string, method *Method) {
	m.ensureGroup(group)
	m.byGroup[group][method.Name] = method
	// The synthetic default/sub groups are lookup indexes over the same methods,
	// not independent copies.
	m.byGroup[DefaultMethodGroup][method.Name] = method
	if method.IsSubscribe() {
		m.byGroup[SubMethodGroup][method.Name] = method
	}
}

func (m *methodGroups) remove(methodName string) {
	for _, methods := range m.byGroup {
		delete(methods, methodName)
	}
}

func (m *methodGroups) ensureGroup(group string) {
	if _, ok := m.byGroup[group]; ok {
		return
	}

	m.byGroup[group] = map[string]*Method{}
}

func (m *methodGroups) mergeFrom(importedMethods *methodGroups) error {
	if importedMethods == nil {
		return nil
	}

	for group := range importedMethods.byGroup {
		m.ensureGroup(group)
	}
	// Each resolved view owns its merged methods, so an adopted import is cloned.
	for methodName, importedMethod := range importedMethods.defaultMethods() {
		method, existed := m.defaultMethods()[methodName]
		if !existed {
			m.add(importedMethods.groupOf(importedMethod), cloneMethod(importedMethod))
			continue
		}
		// A disabled local method means "remove the inherited method" rather
		// than "merge settings into it".
		if !method.Enabled() {
			m.remove(methodName)
			continue
		}
		merged, err := method.inheritFrom(importedMethod)
		if err != nil {
			return err
		}
		if merged != method {
			m.remove(methodName)
			m.add(merged.Group, merged)
		}
	}

	return nil
}

// validate checks every resolved method as a whole, after inheritance: some
// rules span settings a re-declaration and its import declare separately.
func (m *methodGroups) validate() error {
	methods := m.defaultMethods()
	for _, methodName := range slices.Sorted(maps.Keys(methods)) {
		method := methods[methodName]
		if !method.Enabled() || method.data == nil {
			continue
		}
		if err := method.data.validateResolved(); err != nil {
			return fmt.Errorf("method '%s': %s", methodName, err.Error())
		}
	}
	return nil
}

func (m *methodGroups) groupOf(method *Method) string {
	for group, methods := range m.byGroup {
		if group != DefaultMethodGroup && group != SubMethodGroup && methods[method.Name] == method {
			return group
		}
	}
	return method.Group
}

func (m *methodGroups) defaultMethods() map[string]*Method {
	return m.byGroup[DefaultMethodGroup]
}

func (m *methodGroups) method(methodName string) *Method {
	method, ok := m.defaultMethods()[methodName]
	if !ok {
		return nil
	}

	return method
}

func (m *methodGroups) subMethods() map[string]*Method {
	return m.byGroup[SubMethodGroup]
}

func cloneMethod(method *Method) *Method {
	if method == nil {
		return nil
	}

	return new(*method)
}
