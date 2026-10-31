package protocol

import (
	"context"
	"errors"
	"testing"
)

type upstreamOnly struct {
	version    string
	interfaces []Interface
}

func (a *upstreamOnly) Version() string         { return a.version }
func (a *upstreamOnly) Interfaces() []Interface { return a.interfaces }
func (*upstreamOnly) EncodeUpstreamRequest(context.Context, Interface, Request) (RawRequest, error) {
	return RawRequest{}, nil
}
func (*upstreamOnly) NewUpstreamResponseDecoder(Interface) (ResponseDecoder, error) {
	return &testDecoder{}, nil
}

type clientOnly struct {
	version    string
	interfaces []Interface
}

func (a *clientOnly) Version() string         { return a.version }
func (a *clientOnly) Interfaces() []Interface { return a.interfaces }
func (*clientOnly) DecodeClientRequest(context.Context, Interface, RawRequest) (Request, error) {
	return Request{}, nil
}
func (*clientOnly) NewClientResponseEncoder(Interface) (ResponseEncoder, error) {
	return &testEncoder{}, nil
}

type testDecoder struct{ count int }

func (d *testDecoder) Feed(context.Context, RawChunk) ([]Event, error) { d.count++; return nil, nil }
func (*testDecoder) Finish(context.Context) ([]Event, error)           { return nil, nil }

type testEncoder struct{ count int }

func (e *testEncoder) Encode(context.Context, EventBatch) ([]RawChunk, error) {
	e.count++
	return nil, nil
}
func (*testEncoder) Finish(context.Context) ([]RawChunk, error) { return nil, nil }

// This dual-direction implementation is intentionally registered on one side
// in tests; supported methods are not permission to expose a client endpoint.
type dualAdapter struct{ upstreamOnly }

func (*dualAdapter) DecodeClientRequest(context.Context, Interface, RawRequest) (Request, error) {
	return Request{}, nil
}
func (*dualAdapter) NewClientResponseEncoder(Interface) (ResponseEncoder, error) {
	return &testEncoder{}, nil
}

var _ UpstreamAdapter = (*upstreamOnly)(nil)
var _ ClientAdapter = (*clientOnly)(nil)
var _ UpstreamAdapter = (*dualAdapter)(nil)
var _ ClientAdapter = (*dualAdapter)(nil)

func testInterface(id ID) Interface {
	return Interface{Protocol: id, Operation: "generate", Transport: "http"}
}

func TestUpstreamRegistrationNeverExposesClient(t *testing.T) {
	iface := testInterface("upstream-only")
	a := &dualAdapter{upstreamOnly{version: "1", interfaces: []Interface{iface}}}
	r, err := NewRegistry(nil, []UpstreamAdapter{a})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Upstream(iface); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Client(iface); !errors.Is(err, ErrAdapterUnavailable) {
		t.Fatalf("unregistered client direction exposed: %v", err)
	}
	if _, err := r.ResolveBridge(iface, iface); !errors.Is(err, ErrAdapterUnavailable) {
		t.Fatal("missing direction silently accepted")
	}
}

func TestDirectionResolutionAndFrozenDiscovery(t *testing.T) {
	cIface, uIface := testInterface("client"), testInterface("upstream")
	c := &clientOnly{version: "c1", interfaces: []Interface{cIface}}
	u := &upstreamOnly{version: "u1", interfaces: []Interface{uIface}}
	r, err := NewRegistry([]ClientAdapter{c}, []UpstreamAdapter{u})
	if err != nil {
		t.Fatal(err)
	}
	c.interfaces[0] = testInterface("changed")
	c.version = "changed"
	bridge, err := r.ResolveBridge(cIface, uIface)
	if err != nil {
		t.Fatal(err)
	}
	if bridge.Client.Version != "c1" || bridge.Upstream.Version != "u1" {
		t.Fatal("discovery metadata not frozen")
	}
	bridge.Client.Version = "local-change"
	stored, err := r.Client(cIface)
	if err != nil || stored.Version != "c1" {
		t.Fatal("binding copy mutated registry")
	}
	missing := uIface
	missing.Transport = "other"
	if _, err := r.Upstream(missing); !errors.Is(err, ErrAdapterUnavailable) {
		t.Fatal("transport wildcard accepted")
	}
	e1, _ := stored.Adapter.NewClientResponseEncoder(cIface)
	e2, _ := stored.Adapter.NewClientResponseEncoder(cIface)
	if e1 == e2 {
		t.Fatal("response encoder state shared")
	}
}

func TestRegistryRejectsInvalidAndDuplicateRegistration(t *testing.T) {
	iface := testInterface("custom")
	var typedNil *upstreamOnly
	for _, adapters := range [][]UpstreamAdapter{
		{nil}, {typedNil},
		{&upstreamOnly{version: "", interfaces: []Interface{iface}}},
		{&upstreamOnly{version: "1"}},
		{&upstreamOnly{version: "1", interfaces: []Interface{{}}}},
		{&upstreamOnly{version: "1", interfaces: []Interface{iface, iface}}},
		{&upstreamOnly{version: "1", interfaces: []Interface{iface}}, &upstreamOnly{version: "2", interfaces: []Interface{iface}}},
	} {
		if _, err := NewRegistry(nil, adapters); err == nil {
			t.Fatal("invalid registration accepted")
		}
	}
	if _, err := NewRegistry([]ClientAdapter{&clientOnly{version: "1", interfaces: []Interface{iface, iface}}}, nil); err == nil {
		t.Fatal("duplicate client interface accepted")
	}
	// Same interface on opposite sides is valid.
	a := &dualAdapter{upstreamOnly{version: "1", interfaces: []Interface{iface}}}
	if _, err := NewRegistry([]ClientAdapter{a}, []UpstreamAdapter{a}); err != nil {
		t.Fatal(err)
	}
}

func TestBridgeRejectsDifferentOperations(t *testing.T) {
	c, u := testInterface("c"), testInterface("u")
	u.Operation = "search"
	r, err := NewRegistry([]ClientAdapter{&clientOnly{version: "1", interfaces: []Interface{c}}}, []UpstreamAdapter{&upstreamOnly{version: "1", interfaces: []Interface{u}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.ResolveBridge(c, u); err == nil {
		t.Fatal("different operation silently bridged")
	}
}
