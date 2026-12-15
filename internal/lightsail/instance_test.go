package lightsail

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	sdk "github.com/aws/aws-sdk-go-v2/service/lightsail"
	"github.com/aws/aws-sdk-go-v2/service/lightsail/types"

	"github.com/Septrum101/lightsailMon/internal/ipfamily"
)

// call is one recorded Lightsail API request.
type call struct {
	op     string
	params map[string]string
}

// fakeLightsail serves the Lightsail API from an instance document that
// tests change as they go, and records the requests it got.
type fakeLightsail struct {
	mu        sync.Mutex
	instance  string   // the instance document GetInstance returns
	staticIPs []string // the names GetStaticIps lists
	got       []call
	onCall    func(c call) // invoked, unlocked, once a request is recorded
}

func (f *fakeLightsail) setInstance(doc string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.instance = doc
}

func (f *fakeLightsail) setStaticIPs(names ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.staticIPs = names
}

func (f *fakeLightsail) recorded() []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.got)
}

// ops lists the operation names of the recorded requests, in order.
func (f *fakeLightsail) ops() []string {
	var ops []string
	for _, c := range f.recorded() {
		ops = append(ops, c.op)
	}
	return ops
}

// addressTypes lists the ipAddressType of every SetIpAddressType request.
func (f *fakeLightsail) addressTypes() []types.IpAddressType {
	var found []types.IpAddressType
	for _, c := range f.recorded() {
		if c.op == "SetIpAddressType" {
			found = append(found, types.IpAddressType(c.params["ipAddressType"]))
		}
	}
	return found
}

func (f *fakeLightsail) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	const prefix = "Lightsail_20161128."
	target := r.Header.Get("X-Amz-Target")
	if !strings.HasPrefix(target, prefix) {
		http.Error(w, "not a Lightsail request: X-Amz-Target is missing", http.StatusBadRequest)
		return
	}
	op := strings.TrimPrefix(target, prefix)

	var params map[string]string
	_ = json.NewDecoder(r.Body).Decode(&params)

	f.mu.Lock()
	c := call{op: op, params: params}
	f.got = append(f.got, c)
	instance, staticIPs := f.instance, f.staticIPs
	f.mu.Unlock()
	if f.onCall != nil {
		f.onCall(c)
	}

	var body string
	switch op {
	case "GetInstance":
		body = `{"instance":` + instance + `}`
	case "GetStaticIps":
		names := make([]string, len(staticIPs))
		for i, name := range staticIPs {
			names[i] = `{"name":"` + name + `"}`
		}
		body = `{"staticIps":[` + strings.Join(names, ",") + `]}`
	default:
		body = `{"operations":[]}`
	}
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	_, _ = w.Write([]byte(body))
}

// newTestClient returns a client talking to the fake API.
func newTestClient(t *testing.T, f *fakeLightsail) *Client {
	t.Helper()

	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)

	svc := sdk.NewFromConfig(aws.Config{
		Region:      "ap-northeast-1",
		Credentials: credentials.NewStaticCredentialsProvider("test", "test", ""),
	}, func(o *sdk.Options) {
		o.BaseEndpoint = aws.String(srv.URL)
	})
	return &Client{svc: svc, region: "ap-northeast-1"}
}

// newTestInstance returns the instance "inst" as the fake API describes it.
func newTestInstance(t *testing.T, f *fakeLightsail) *Instance {
	t.Helper()
	return NewInstance(newTestClient(t, f), "inst", "ap-northeast-1", nil)
}

// Instance documents as GetInstance returns them.
func ipv4Only(ipv4 string) string {
	return `{"name":"inst","ipAddressType":"ipv4","publicIpAddress":"` + ipv4 + `"}`
}

func dualStack(ipv4, ipv6 string) string {
	addresses := "[]"
	if ipv6 != "" {
		addresses = `["` + ipv6 + `"]`
	}
	return `{"name":"inst","ipAddressType":"dualstack","publicIpAddress":"` + ipv4 + `","ipv6Addresses":` + addresses + `}`
}

func ipv6Only(ipv6 string) string {
	return `{"name":"inst","ipAddressType":"ipv6","ipv6Addresses":["` + ipv6 + `"]}`
}

// skipWaits makes the wait inside a rotation negligible for the test.
func skipWaits(t *testing.T) {
	t.Helper()

	previous := rotationWait
	rotationWait = time.Millisecond
	t.Cleanup(func() { rotationWait = previous })
}

func TestResolveReturnsTheAddress(t *testing.T) {
	f := &fakeLightsail{instance: dualStack("203.0.113.7", "2001:db8::1")}
	inst := newTestInstance(t, f)
	ctx := context.Background()

	cases := map[ipfamily.Family]string{ipfamily.IPv4: "203.0.113.7", ipfamily.IPv6: "2001:db8::1"}
	for family, want := range cases {
		got, err := inst.Resolve(ctx, family)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", family, err)
		}
		if got != want {
			t.Errorf("%s: Resolve = %q, want %q", family, got, want)
		}
	}
	// Nothing had to be changed on the instance.
	if ops := f.ops(); !slices.Equal(ops, []string{"GetInstance", "GetInstance"}) {
		t.Errorf("requests = %v, want two GetInstance", ops)
	}
}

func TestResolveIPv6UpgradesAnIPv4OnlyInstance(t *testing.T) {
	skipWaits(t)

	f := &fakeLightsail{instance: ipv4Only("203.0.113.7")}
	// Enabling dual-stack is what gets the instance an IPv6 address.
	f.onCall = func(c call) {
		if c.op == "SetIpAddressType" {
			f.setInstance(dualStack("203.0.113.7", "2001:db8::1"))
		}
	}
	inst := newTestInstance(t, f)

	got, err := inst.Resolve(context.Background(), ipfamily.IPv6)
	if err != nil {
		t.Fatal(err)
	}
	if got != "2001:db8::1" {
		t.Fatalf("Resolve = %q, want 2001:db8::1", got)
	}
	if got := inst.Address(ipfamily.IPv4); got != "203.0.113.7" {
		t.Errorf("IPv4 = %q after the upgrade, want 203.0.113.7 kept", got)
	}
	if got := f.addressTypes(); !slices.Equal(got, []types.IpAddressType{types.IpAddressTypeDualstack}) {
		t.Errorf("address types set = %v, want only dualstack", got)
	}
}

func TestResolveIPv6LeavesAnIPv6OnlyInstanceAlone(t *testing.T) {
	f := &fakeLightsail{instance: ipv6Only("2001:db8::1")}
	inst := newTestInstance(t, f)

	got, err := inst.Resolve(context.Background(), ipfamily.IPv6)
	if err != nil {
		t.Fatal(err)
	}
	if got != "2001:db8::1" {
		t.Fatalf("Resolve = %q, want 2001:db8::1", got)
	}
	// Switching its IP address type would change the instance bundle.
	if len(f.addressTypes()) != 0 {
		t.Errorf("SetIpAddressType was called with %v, want the instance left alone", f.addressTypes())
	}
}

func TestResolveIPv4OnAnIPv6OnlyInstanceFails(t *testing.T) {
	f := &fakeLightsail{instance: ipv6Only("2001:db8::1")}
	inst := newTestInstance(t, f)

	_, err := inst.Resolve(context.Background(), ipfamily.IPv4)
	if err == nil || !strings.Contains(err.Error(), "IPv6-only") {
		t.Fatalf("expected an error naming the instance IPv6-only, got %v", err)
	}
	if len(f.addressTypes()) != 0 {
		t.Errorf("SetIpAddressType was called with %v, want the instance left alone", f.addressTypes())
	}
}

func TestResolveFailsWhileNoAddressIsAssigned(t *testing.T) {
	f := &fakeLightsail{instance: dualStack("203.0.113.7", "")}
	inst := newTestInstance(t, f)

	_, err := inst.Resolve(context.Background(), ipfamily.IPv6)
	if err == nil || !strings.Contains(err.Error(), "no address for tcp6") {
		t.Fatalf("expected an error about the missing address, got %v", err)
	}
}

func TestRefreshForgetsALostAddress(t *testing.T) {
	f := &fakeLightsail{instance: dualStack("203.0.113.7", "2001:db8::1")}
	inst := newTestInstance(t, f)

	if err := inst.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The static IP is detached: until the new one shows up there is none.
	f.setInstance(dualStack("", "2001:db8::1"))
	if err := inst.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := inst.Address(ipfamily.IPv4); got != "" {
		t.Fatalf("IPv4 = %q, want it forgotten", got)
	}
}

func TestWaitAddressPollsUntilAssigned(t *testing.T) {
	f := &fakeLightsail{instance: ipv4Only("")}
	f.onCall = func(c call) {
		if c.op == "GetInstance" {
			f.setInstance(ipv4Only("203.0.113.7"))
		}
	}
	inst := newTestInstance(t, f)

	start := time.Now()
	if err := inst.waitAddress(context.Background(), ipfamily.IPv4); err != nil {
		t.Fatal(err)
	}
	if got := inst.Address(ipfamily.IPv4); got != "203.0.113.7" {
		t.Fatalf("IPv4 = %q, want 203.0.113.7", got)
	}
	if ops := f.ops(); len(ops) != 2 {
		t.Fatalf("expected 2 GetInstance requests, got %v", ops)
	}
	// The second poll only comes after the jittered base delay.
	if waited := time.Since(start); waited < readyBaseDelay/2 {
		t.Fatalf("polled again after only %v", waited)
	}
}

func TestWaitAddressStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	f := &fakeLightsail{instance: ipv4Only("")}
	f.onCall = func(c call) {
		if c.op == "GetInstance" && len(f.recorded()) == 2 {
			cancel()
		}
	}
	inst := newTestInstance(t, f)

	if err := inst.waitAddress(ctx, ipfamily.IPv4); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if ops := f.ops(); len(ops) != 2 {
		t.Fatalf("expected the poll to stop after 2 requests, got %v", ops)
	}
}

func TestRotateIPv4AttachesAndDetachesTheStaticIP(t *testing.T) {
	skipWaits(t)

	f := &fakeLightsail{instance: dualStack("203.0.113.7", "2001:db8::1")}
	// The new dynamic address appears once the static IP is detached.
	f.onCall = func(c call) {
		if c.op == "DetachStaticIp" {
			f.setInstance(dualStack("203.0.113.8", "2001:db8::1"))
		}
	}
	inst := newTestInstance(t, f)

	got, err := inst.Rotate(context.Background(), ipfamily.IPv4)
	if err != nil {
		t.Fatal(err)
	}
	if got != "203.0.113.8" {
		t.Fatalf("Rotate = %q, want the new address 203.0.113.8", got)
	}
	if ops := f.ops(); !slices.Equal(ops, []string{"GetInstance", "AttachStaticIp", "DetachStaticIp", "GetInstance"}) {
		t.Fatalf("requests = %v, want attach and detach between two reads", ops)
	}
	// The IPv6 is not what a static IP touches.
	if got := inst.Address(ipfamily.IPv6); got != "2001:db8::1" {
		t.Errorf("IPv6 = %q, want 2001:db8::1 kept", got)
	}
}

func TestRotateIPv6TogglesDualStackOnADualStackInstance(t *testing.T) {
	skipWaits(t)

	f := &fakeLightsail{instance: dualStack("203.0.113.7", "2001:db8::1")}
	// The new address appears once dual-stack is back on.
	f.onCall = func(c call) {
		if c.op == "SetIpAddressType" && c.params["ipAddressType"] == "dualstack" {
			f.setInstance(dualStack("203.0.113.7", "2001:db8::2"))
		}
	}
	inst := newTestInstance(t, f)

	got, err := inst.Rotate(context.Background(), ipfamily.IPv6)
	if err != nil {
		t.Fatal(err)
	}
	if got != "2001:db8::2" {
		t.Fatalf("Rotate = %q, want the new address 2001:db8::2", got)
	}
	want := []types.IpAddressType{types.IpAddressTypeIpv4, types.IpAddressTypeDualstack}
	if got := f.addressTypes(); !slices.Equal(got, want) {
		t.Fatalf("address types set = %v, want %v", got, want)
	}
}

func TestRotateIPv6OnAnIPv6OnlyInstanceIsRefused(t *testing.T) {
	f := &fakeLightsail{instance: ipv6Only("2001:db8::1")}
	inst := newTestInstance(t, f)

	_, err := inst.Rotate(context.Background(), ipfamily.IPv6)
	if !errors.Is(err, ErrNotRotatable) {
		t.Fatalf("expected ErrNotRotatable, got %v", err)
	}
	// Only the read that found the type happened.
	if ops := f.ops(); !slices.Equal(ops, []string{"GetInstance"}) {
		t.Errorf("requests = %v, want only GetInstance", ops)
	}
}

func TestRotateIPv4IsRefusedWithoutAnIPv4(t *testing.T) {
	f := &fakeLightsail{instance: ipv6Only("2001:db8::1")}
	inst := newTestInstance(t, f)

	if _, err := inst.Rotate(context.Background(), ipfamily.IPv4); err == nil {
		t.Fatal("expected an error, the instance has no IPv4 to rotate")
	}
	if ops := f.ops(); !slices.Equal(ops, []string{"GetInstance"}) {
		t.Errorf("requests = %v, want only GetInstance", ops)
	}
}

func TestRotationsTakeTurnsPerClient(t *testing.T) {
	skipWaits(t)

	f := &fakeLightsail{instance: dualStack("203.0.113.7", "2001:db8::1")}
	client := newTestClient(t, f)
	ctx := context.Background()

	// The lock is held from attach to detach, so a second rotation on the
	// same client waits for the first one instead of fighting over the
	// single static IP.
	client.staticIPMu.Lock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		a := NewInstance(client, "a", "ap-northeast-1", nil)
		_ = a.rotateIPv4(ctx)
	}()

	select {
	case <-done:
		t.Fatal("the second rotation ran while the static IP was taken")
	case <-time.After(50 * time.Millisecond):
	}
	client.staticIPMu.Unlock()
	<-done
	if ops := f.ops(); !slices.Equal(ops, []string{"AttachStaticIp", "DetachStaticIp"}) {
		t.Errorf("requests = %v, want attach then detach", ops)
	}
}
