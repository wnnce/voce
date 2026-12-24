package engine

import (
	"fmt"
	"maps"
	"slices"
	"sync"
)

const LocalNamespace = "local"

var localPluginResource = NewPluginResource(LocalNamespace)

type PluginResource struct {
	namespace string
	mutex     sync.RWMutex
	builders  map[string]PluginBuilder
}

func NewPluginResource(namespace string) *PluginResource {
	return &PluginResource{
		namespace: namespace,
		builders:  make(map[string]PluginBuilder),
	}
}

func LocalPluginResource() *PluginResource {
	return localPluginResource
}

func RegisterPlugin[T PluginConfig](factory PluginFactory[T], meta PluginMetadata) error {
	return localPluginResource.Register(factory, meta)
}

func (r *PluginResource) Register[T PluginConfig](factory PluginFactory[T], meta PluginMetadata) error {
	return r.RegisterBuilder(&GenericBuilder[T]{
		meta:    meta,
		factory: factory,
	})
}

func (r *PluginResource) Namespace() string {
	return r.namespace
}

func (r *PluginResource) RegisterBuilder(builder PluginBuilder) error {
	if builder == nil {
		return fmt.Errorf("%w: builder is nil", ErrPluginInvalid)
	}
	name := builder.Name()
	if name == "" {
		return fmt.Errorf("%w: builder name is empty", ErrPluginInvalid)
	}
	for _, port := range builder.Ports() {
		if err := port.Validate(); err != nil {
			return err
		}
	}

	r.mutex.Lock()
	defer r.mutex.Unlock()
	if _, ok := r.builders[name]; ok {
		return fmt.Errorf("%w: %s in resource %s", ErrPluginDuplicate, name, r.namespace)
	}
	r.builders[name] = builder
	return nil
}

func (r *PluginResource) LoadBuilder(name string) PluginBuilder {
	r.mutex.RLock()
	defer r.mutex.RUnlock()
	return r.builders[name]
}

func (r *PluginResource) ListBuilders() []PluginBuilder {
	r.mutex.RLock()
	defer r.mutex.RUnlock()

	names := slices.Sorted(maps.Keys(r.builders))
	builders := make([]PluginBuilder, 0, len(names))
	for _, name := range names {
		builders = append(builders, r.builders[name])
	}
	return builders
}
