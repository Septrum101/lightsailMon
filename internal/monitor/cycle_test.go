package monitor

import (
	"context"
	"log/slog"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Septrum101/lightsailMon/internal/ipfamily"
	"github.com/Septrum101/lightsailMon/internal/node"
)

// fakeInstance is the instance behind a test node. Its rotations never
// help: the address stays what it was. It notices two rotations overlapping.
type fakeInstance struct {
	name      string
	region    string
	addresses map[ipfamily.Family]string

	mu         sync.Mutex
	rotations  int
	concurrent int
	overlapped bool
}

func (f *fakeInstance) Name() string   { return f.name }
func (f *fakeInstance) Region() string { return f.region }

func (f *fakeInstance) Address(family ipfamily.Family) string {
	return f.addresses[family]
}

func (f *fakeInstance) Resolve(_ context.Context, family ipfamily.Family) (string, error) {
	return f.Address(family), nil
}

func (f *fakeInstance) Rotate(_ context.Context, family ipfamily.Family) (string, error) {
	f.mu.Lock()
	f.rotations++
	f.concurrent++
	if f.concurrent > 1 {
		f.overlapped = true
	}
	f.mu.Unlock()

	time.Sleep(20 * time.Millisecond)

	f.mu.Lock()
	f.concurrent--
	f.mu.Unlock()
	return f.Address(family), nil
}

func (f *fakeInstance) rotated() (int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rotations, f.overlapped
}

// fakeStaticIP counts the allocations and releases of the managed static IP.
type fakeStaticIP struct {
	allocated int
	released  int
}

func (f *fakeStaticIP) AllocateManagedStaticIP(context.Context) error {
	f.allocated++
	return nil
}

func (f *fakeStaticIP) ReleaseManagedStaticIP(context.Context) error {
	f.released++
	return nil
}

// newTestService returns a service with the nodes, room for all of them in
// the worker pool, and each node's instance also as its static IP client.
func newTestService(t *testing.T, nodes ...*node.Node) *Service {
	t.Helper()

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	s := &Service{
		logger: slog.Default(),
		nodes:  nodes,
		client: map[*node.Node]staticIPClient{},
		worker: make(chan struct{}, len(nodes)),
		ctx:    ctx,
		cancel: cancel,
	}
	for _, n := range nodes {
		s.client[n] = &fakeStaticIP{}
	}
	return s
}

// newInstance returns an instance of the region whose address of each
// family is the loopback address of that family.
func newInstance(name, region string) *fakeInstance {
	return &fakeInstance{name: name, region: region, addresses: map[ipfamily.Family]string{
		ipfamily.IPv4: "127.0.0.1", ipfamily.IPv6: "::1",
	}}
}

// blockedNode returns a node on a loopback port nothing listens on, so every
// probe finds it blocked.
func blockedNode(t *testing.T, inst *fakeInstance, f ipfamily.Family) *node.Node {
	t.Helper()

	l, err := net.Listen(string(f), net.JoinHostPort(inst.Address(f), "0"))
	if err != nil {
		t.Skipf("no %s loopback here: %v", f, err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()

	return node.New(context.Background(), inst, f, inst.name+".example.com", port, node.Options{ProbeTimeout: time.Second})
}

func staticIPOf(s *Service, n *node.Node) *fakeStaticIP {
	return s.client[n].(*fakeStaticIP)
}

// TestBlockedNodeIsRenewedAndReportedOnce goes from the probe to the
// rotations: a blocked node is handed to the renewal once and rotated until
// the attempts run out, with the managed static IP around it.
func TestBlockedNodeIsRenewedAndReportedOnce(t *testing.T) {
	restore := node.SpeedUpProbes()
	defer restore()

	inst := newInstance("a", "ap-northeast-1")
	n := blockedNode(t, inst, ipfamily.IPv4)
	s := newTestService(t, n)

	blocked := s.blockedNodes(true)
	if len(blocked) != 1 || blocked[0] != n {
		t.Fatalf("blocked = %v, want only the node", blocked)
	}

	s.renew(blocked)

	if rotations, _ := inst.rotated(); rotations != 3 {
		t.Errorf("rotations = %d, want the 3 attempts of one renewal", rotations)
	}
	if ip := staticIPOf(s, n); ip.allocated != 1 || ip.released != 1 {
		t.Errorf("static IP allocated %d times and released %d times, want once each", ip.allocated, ip.released)
	}
}

func TestReachableNodeIsLeftAlone(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	inst := newInstance("a", "ap-northeast-1")
	n := node.New(context.Background(), inst, ipfamily.IPv4, "a.example.com", l.Addr().(*net.TCPAddr).Port, node.Options{ProbeTimeout: time.Second})
	s := newTestService(t, n)

	blocked := s.blockedNodes(true)
	s.renew(blocked)

	if len(blocked) != 0 {
		t.Errorf("blocked = %v, want none: the node answers", blocked)
	}
	if rotations, _ := inst.rotated(); rotations != 0 {
		t.Errorf("rotations = %d, want none", rotations)
	}
	if ip := staticIPOf(s, n); ip.allocated != 0 {
		t.Errorf("static IP allocated %d times, want none", ip.allocated)
	}
}

// TestIPv6NodesAreSkippedWithoutHostIPv6 covers the gate before the probe:
// from a host without IPv6 nothing can be said about a tcp6 node, so it is
// neither probed nor renewed.
func TestIPv6NodesAreSkippedWithoutHostIPv6(t *testing.T) {
	restore := node.SpeedUpProbes()
	defer restore()

	inst := newInstance("a", "ap-northeast-1")
	n := blockedNode(t, inst, ipfamily.IPv6)
	s := newTestService(t, n)

	blocked := s.blockedNodes(false)
	s.renew(blocked)

	// Probed, it would have been found blocked.
	if len(blocked) != 0 {
		t.Errorf("blocked = %v, want the tcp6 node skipped", blocked)
	}
}

// TestRenewAllocatesTheStaticIPOncePerClient covers the dedupe: every IPv4
// rotation of a region shares one managed static IP, and a region without
// an IPv4 rotation gets none.
func TestRenewAllocatesTheStaticIPOncePerClient(t *testing.T) {
	restore := node.SpeedUpProbes()
	defer restore()

	region := &fakeStaticIP{}
	other := &fakeStaticIP{}
	a := blockedNode(t, newInstance("a", "ap-northeast-1"), ipfamily.IPv4)
	b := blockedNode(t, newInstance("b", "ap-northeast-1"), ipfamily.IPv4)
	c := blockedNode(t, newInstance("c", "us-east-1"), ipfamily.IPv6)
	s := newTestService(t, a, b, c)
	s.client[a], s.client[b], s.client[c] = region, region, other

	s.renew([]*node.Node{a, b, c})

	if region.allocated != 1 || region.released != 1 {
		t.Errorf("the region's static IP was allocated %d times and released %d times, want once each", region.allocated, region.released)
	}
	if other.allocated != 0 || other.released != 0 {
		t.Errorf("a region without an IPv4 rotation got the static IP: allocated %d times, released %d times", other.allocated, other.released)
	}
}

// TestAnInstancesRotationsNeverOverlap covers both nodes of one instance
// being blocked: they are renewed one after another, in either order.
func TestAnInstancesRotationsNeverOverlap(t *testing.T) {
	restore := node.SpeedUpProbes()
	defer restore()

	inst := newInstance("a", "ap-northeast-1")
	a4 := blockedNode(t, inst, ipfamily.IPv4)
	a6 := blockedNode(t, inst, ipfamily.IPv6)
	s := newTestService(t, a4, a6)

	blocked := s.blockedNodes(true)
	if len(blocked) != 2 || !slices.Contains(blocked, a4) || !slices.Contains(blocked, a6) {
		t.Fatalf("blocked = %v, want both nodes", blocked)
	}
	s.renew(blocked)

	rotations, overlapped := inst.rotated()
	if rotations != 6 {
		t.Errorf("rotations = %d, want 3 attempts for each of the two nodes", rotations)
	}
	if overlapped {
		t.Error("two rotations of the same instance ran at the same time")
	}
}

func TestRenewNothing(t *testing.T) {
	s := newTestService(t)
	s.renew(nil) // must not touch any client
}

func TestRenewGroupsByInstance(t *testing.T) {
	// The same name in another region is another instance.
	a := newInstance("a", "ap-northeast-1")
	b := newInstance("a", "us-east-1")
	newNode := func(inst *fakeInstance, f ipfamily.Family) *node.Node {
		return node.New(context.Background(), inst, f, inst.name+".example.com", 8080, node.Options{})
	}
	a4, a6, b6 := newNode(a, ipfamily.IPv4), newNode(a, ipfamily.IPv6), newNode(b, ipfamily.IPv6)

	// Groups keep the order in which the instances first appear.
	groups := renewGroups([]*node.Node{a6, b6, a4})
	want := [][]*node.Node{{a6, a4}, {b6}}
	if len(groups) != len(want) {
		t.Fatalf("got %d groups, want %d", len(groups), len(want))
	}
	for i := range want {
		if !slices.Equal(groups[i], want[i]) {
			t.Errorf("group %d has %d nodes, want %d in that order", i, len(groups[i]), len(want[i]))
		}
	}
}
