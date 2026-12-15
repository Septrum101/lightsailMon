package lightsail

import (
	"context"
	"slices"
	"testing"
)

func TestAllocateReleasesALeftoverFirst(t *testing.T) {
	f := &fakeLightsail{}
	f.setStaticIPs(managedStaticIP, "keep-me")
	client := newTestClient(t, f)

	if err := client.AllocateManagedStaticIP(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []string{"GetStaticIps", "ReleaseStaticIp", "AllocateStaticIp"}
	if ops := f.ops(); !slices.Equal(ops, want) {
		t.Fatalf("requests = %v, want %v", ops, want)
	}
	// The other static IP of the account is not this tool's to release.
	calls := f.recorded()
	if got := calls[1].params["staticIpName"]; got != managedStaticIP {
		t.Errorf("released %q, want only %s", got, managedStaticIP)
	}
	if got := calls[2].params["staticIpName"]; got != managedStaticIP {
		t.Errorf("allocated %q, want %s", got, managedStaticIP)
	}
}

func TestReleaseLeavesOtherStaticIPsAlone(t *testing.T) {
	f := &fakeLightsail{}
	f.setStaticIPs("keep-me", managedStaticIP)
	client := newTestClient(t, f)

	if err := client.ReleaseManagedStaticIP(context.Background()); err != nil {
		t.Fatal(err)
	}
	calls := f.recorded()
	if ops := f.ops(); !slices.Equal(ops, []string{"GetStaticIps", "ReleaseStaticIp"}) {
		t.Fatalf("requests = %v, want a release of the managed static IP only", ops)
	}
	if got := calls[1].params["staticIpName"]; got != managedStaticIP {
		t.Errorf("released %q, want only %s", got, managedStaticIP)
	}
}

func TestReleaseWithoutAManagedStaticIP(t *testing.T) {
	f := &fakeLightsail{}
	f.setStaticIPs("keep-me")
	client := newTestClient(t, f)

	if err := client.ReleaseManagedStaticIP(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ops := f.ops(); !slices.Equal(ops, []string{"GetStaticIps"}) {
		t.Fatalf("requests = %v, want nothing released", ops)
	}
}
