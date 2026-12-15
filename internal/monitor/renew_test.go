package monitor

import (
	"context"
	"slices"
	"testing"

	"github.com/Septrum101/lightsailMon/internal/ipfamily"
	"github.com/Septrum101/lightsailMon/internal/node"
)

// fakeInstance names the instance a test node belongs to.
type fakeInstance struct {
	name   string
	region string
}

func (f *fakeInstance) Name() string   { return f.name }
func (f *fakeInstance) Region() string { return f.region }

func (f *fakeInstance) Address(ipfamily.Family) string { return "203.0.113.7" }
func (f *fakeInstance) Resolve(_ context.Context, _ ipfamily.Family) (string, error) {
	return "203.0.113.7", nil
}
func (f *fakeInstance) Rotate(_ context.Context, _ ipfamily.Family) (string, error) {
	return "203.0.113.8", nil
}

func TestRenewGroupsByInstance(t *testing.T) {
	a := &fakeInstance{name: "a", region: "ap-northeast-1"}
	b := &fakeInstance{name: "b", region: "ap-northeast-1"}
	// The same name in another region is another instance.
	b2 := &fakeInstance{name: "b", region: "us-east-1"}
	newNode := func(inst *fakeInstance, f ipfamily.Family) *node.Node {
		return node.New(context.Background(), inst, f, inst.name+".example.com", 8080, node.Options{})
	}

	nodes := []*node.Node{
		newNode(b2, ipfamily.IPv4),
		newNode(a, ipfamily.IPv6),
		newNode(b, ipfamily.IPv6),
		newNode(a, ipfamily.IPv4),
		newNode(b, ipfamily.IPv4),
	}

	groups := renewGroups(nodes)

	// Each instance's nodes end up together, in the order blocked first.
	want := [][]*node.Node{{nodes[0]}, {nodes[1], nodes[3]}, {nodes[2], nodes[4]}}
	if len(groups) != len(want) {
		t.Fatalf("got %d groups, want %d: %v", len(groups), len(want), groups)
	}
	for i := range want {
		if !slices.Equal(groups[i], want[i]) {
			t.Errorf("group %d = %v, want %v", i, groups[i], want[i])
		}
	}
}

func TestRenewGroupsNothing(t *testing.T) {
	if groups := renewGroups(nil); len(groups) != 0 {
		t.Fatalf("got groups %v, want none", groups)
	}
}
