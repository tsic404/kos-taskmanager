// TASK-TC-1, the requested-upgrade branch of the pending-upgrades item: an
// application that carries a requested upgrade target it has not reached yet,
// but is not reconciling it now, is reported as pending with the target it asks
// for (KOSD-C-53). A rolled-back request is not pending, and a settled target
// already reached is not pending either.
package tasktc1

import (
	"testing"

	"github.com/tsic404/kos-taskmanager/app"
	"github.com/tsic404/kos-taskmanager/tests/acceptance/fixtures"
)

// pendingRows reads the pending-upgrades item and returns one row per application
// the item names, carrying both the state and the target it reports.
func pendingRows(t *testing.T, world *world) map[string]map[string]any {
	t.Helper()
	page := world.read(t, fixtures.Owner)
	rows := map[string]map[string]any{}
	for _, row := range fixtures.ObjectsOf(t, fixtures.ValueOf(t, page, app.ItemPendingUpgrades), "pending") {
		name, _ := row["name"].(string)
		rows[name] = row
	}
	return rows
}

func TestRequestedUpgradeNotYetReached__IsPendingWithItsTarget(t *testing.T) {
	world := newWorld(t)
	// cart is not reconciling now (phase Ready), yet it carries a requested
	// target the applied baseline has not reached: the version discovery
	// reports it as requested (KOSD-C-53, TASK-C-1).
	fixtures.Application(t, world.cluster, fixtures.ApplicationOptions{
		Namespace: namespace, Name: "cart", Owner: owner,
		AppliedDigest: "sha256:cart-v1", UpgradeTarget: "sha256:cart-v2",
	})
	row := pendingRows(t, world)["cart"]
	if row == nil {
		t.Fatal("cart is not reported pending, want a requested row")
	}
	if state, _ := row["state"].(string); state != "requested" {
		t.Fatalf("cart pending state = %q, want requested", state)
	}
	// The state alone would stay green even if the reader reported the wrong
	// digest: assert the same row names the target cart asked for.
	if target, _ := row["target"].(string); target != "sha256:cart-v2" {
		t.Errorf("cart pending target = %q, want sha256:cart-v2 on the same row", target)
	}
}

func TestRequestedUpgradeRolledBack__IsNotPending(t *testing.T) {
	world := newWorld(t)
	fixtures.Application(t, world.cluster, fixtures.ApplicationOptions{
		Namespace: namespace, Name: "cart", Owner: owner,
		AppliedDigest: "sha256:cart-v1", UpgradeTarget: "sha256:cart-v2",
		UpgradeRolledBack: true,
	})
	if _, ok := pendingRows(t, world)["cart"]; ok {
		t.Fatalf("a rolled-back upgrade is reported pending, want no entry")
	}
}

func TestRequestedUpgradeAlreadySettled__IsNotPending(t *testing.T) {
	world := newWorld(t)
	// The applied baseline already equals the requested target, so the
	// upgrade is settled and must not be reported as pending.
	fixtures.Application(t, world.cluster, fixtures.ApplicationOptions{
		Namespace: namespace, Name: "cart", Owner: owner,
		AppliedDigest: "sha256:cart-v2", UpgradeTarget: "sha256:cart-v2",
	})
	if _, ok := pendingRows(t, world)["cart"]; ok {
		t.Fatalf("a settled upgrade is reported pending, want no entry")
	}
}
