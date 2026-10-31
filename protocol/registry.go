package protocol

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
)

var ErrAdapterUnavailable = errors.New("adapter direction unavailable")

// Bindings freeze discovery metadata. The adapter implementation must remain
// immutable for the lifetime of a registry; upgrades construct a new registry.
type ClientBinding struct {
	Interface Interface
	Version   string
	Adapter   ClientAdapter
}

type UpstreamBinding struct {
	Interface Interface
	Version   string
	Adapter   UpstreamAdapter
}

// Registry is immutable after construction and requires no hot-path lock.
// Registration is explicit per direction, never inferred by a type assertion:
// implementing both interfaces must not automatically expose a client endpoint.
type Registry struct {
	clients   map[Interface]ClientBinding
	upstreams map[Interface]UpstreamBinding
}

func NewRegistry(clients []ClientAdapter, upstreams []UpstreamAdapter) (*Registry, error) {
	r := &Registry{clients: map[Interface]ClientBinding{}, upstreams: map[Interface]UpstreamBinding{}}
	for _, adapter := range clients {
		if nilAdapter(adapter) {
			return nil, errors.New("nil client adapter")
		}
		version := adapter.Version()
		interfaces := adapter.Interfaces()
		if err := validateRegistration(version, interfaces); err != nil {
			return nil, fmt.Errorf("client: %w", err)
		}
		for _, iface := range interfaces {
			if _, exists := r.clients[iface]; exists {
				return nil, fmt.Errorf("duplicate client interface %+v", iface)
			}
			r.clients[iface] = ClientBinding{Interface: iface, Version: version, Adapter: adapter}
		}
	}
	for _, adapter := range upstreams {
		if nilAdapter(adapter) {
			return nil, errors.New("nil upstream adapter")
		}
		version := adapter.Version()
		interfaces := adapter.Interfaces()
		if err := validateRegistration(version, interfaces); err != nil {
			return nil, fmt.Errorf("upstream: %w", err)
		}
		for _, iface := range interfaces {
			if _, exists := r.upstreams[iface]; exists {
				return nil, fmt.Errorf("duplicate upstream interface %+v", iface)
			}
			r.upstreams[iface] = UpstreamBinding{Interface: iface, Version: version, Adapter: adapter}
		}
	}
	return r, nil
}

func validateRegistration(version string, interfaces []Interface) error {
	if strings.TrimSpace(version) == "" || version != strings.TrimSpace(version) {
		return errors.New("adapter version required without surrounding whitespace")
	}
	if len(interfaces) == 0 {
		return errors.New("adapter must declare at least one interface")
	}
	for _, iface := range interfaces {
		if err := iface.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func nilAdapter(adapter any) bool {
	if adapter == nil {
		return true
	}
	v := reflect.ValueOf(adapter)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}

func (r *Registry) Client(iface Interface) (ClientBinding, error) {
	if err := iface.Validate(); err != nil {
		return ClientBinding{}, err
	}
	if r != nil {
		if binding, ok := r.clients[iface]; ok {
			return binding, nil
		}
	}
	return ClientBinding{}, fmt.Errorf("%w: client %+v", ErrAdapterUnavailable, iface)
}

func (r *Registry) Upstream(iface Interface) (UpstreamBinding, error) {
	if err := iface.Validate(); err != nil {
		return UpstreamBinding{}, err
	}
	if r != nil {
		if binding, ok := r.upstreams[iface]; ok {
			return binding, nil
		}
	}
	return UpstreamBinding{}, fmt.Errorf("%w: upstream %+v", ErrAdapterUnavailable, iface)
}

type Bridge struct {
	Client   ClientBinding
	Upstream UpstreamBinding
}

// ResolveBridge resolves only the semantic path, before upstream admission.
// Presence proves direction availability, not preservation of every request
// feature: capability checks and conversion errors remain mandatory. Native
// passthrough is selected separately and must not be forced through this API.
func (r *Registry) ResolveBridge(client, upstream Interface) (Bridge, error) {
	c, err := r.Client(client)
	if err != nil {
		return Bridge{}, err
	}
	u, err := r.Upstream(upstream)
	if err != nil {
		return Bridge{}, err
	}
	if client.Operation != upstream.Operation {
		return Bridge{}, errors.New("bridge operation mismatch")
	}
	return Bridge{Client: c, Upstream: u}, nil
}
