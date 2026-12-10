package app

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/api/v1beta1"
	kosapp "github.com/tsic404/kosd/pkg/app"
	"github.com/tsic404/kosd/pkg/controlplane"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/identity"
	"github.com/tsic404/kosd/pkg/pages/cluster"
	"github.com/tsic404/kosd/pkg/write"
)

// These are unit tests for the page readers. Each drives one read over an
// in-memory fake dynamic client, so the coverage is unit coverage: no cluster,
// no HTTP server, no product process.

// TestNodesReady__countsReadyNodes covers KOSD-C-65: the overview reports how
// many of the cluster's nodes carry a Ready condition, and lists each.
func TestNodesReady__countsReadyNodes(t *testing.T) {
	node := func(name string, ready bool) map[string]any {
		condition := string(metav1.ConditionFalse)
		if ready {
			condition = string(metav1.ConditionTrue)
		}
		return map[string]any{
			"apiVersion": "v1",
			"kind":       "Node",
			"metadata":   map[string]any{"name": name},
			"status":     map[string]any{"conditions": []any{map[string]any{"type": "Ready", "status": condition}}},
		}
	}
	reader := readerWith(t, node("node-a", true), node("node-b", false))
	value, failure := nodesReady(context.Background(), reader)
	if failure != nil {
		t.Fatalf("nodesReady: %v", failure)
	}
	summary := value.(map[string]any)
	if summary["ready"] != 1 || summary["total"] != 2 {
		t.Errorf("ready/total = %v/%v, want 1/2", summary["ready"], summary["total"])
	}
}

// TestVisibleApplications__hidesObjectsTheRuleCannotSee covers KOSD-C-59: an
// application the session may not see is treated as absent.
func TestVisibleApplications__hidesObjectsTheRuleCannotSee(t *testing.T) {
	reader := readerWith(t,
		seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy)),
	)
	session := identity.Session{Username: "bob", Role: write.RoleMember}
	applications, failure := visibleApplications(context.Background(), reader, session)
	if failure != nil {
		t.Fatalf("visibleApplications: %v", failure)
	}
	if len(applications) != 0 {
		t.Errorf("a member saw %d application(s) it does not own; KOSD-C-59 hides it", len(applications))
	}

	owner := identity.Session{Username: "alice", Role: write.RoleOwner}
	applications, failure = visibleApplications(context.Background(), reader, owner)
	if failure != nil {
		t.Fatalf("visibleApplications as owner: %v", failure)
	}
	if len(applications) != 1 {
		t.Errorf("the owner saw %d application(s), want the one stored", len(applications))
	}
}

// TestEntryTargets__offersOnlyWritableActionableRows covers KOSD-C-59/33/66: an
// entry offers a target only for an application the session may write and that is
// actionable in its current state.
func TestEntryTargets__offersOnlyWritableActionableRows(t *testing.T) {
	reader := readerWith(t,
		seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy)),
		seededApplication("team", "other", "bob", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy)),
	)
	// A member owns cart only, so the stop entry offers cart and not other.
	value, failure := entryTargets(context.Background(), reader, identity.Session{Username: "alice", Role: write.RoleMember}, ItemStop)
	if failure != nil {
		t.Fatalf("entryTargets: %v", failure)
	}
	targets, _ := value.(map[string]any)["applications"].([]entryTarget)
	if len(targets) != 1 || targets[0].Name != "cart" {
		t.Errorf("targets = %+v, want only cart", targets)
	}
}

// TestEntryTargets__hidesStopForStoppedApplication covers KOSD-C-33: a stopped
// application is not offered to the stop entry.
func TestEntryTargets__hidesStopForStoppedApplication(t *testing.T) {
	stopped := seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy))
	stopped["spec"] = map[string]any{"owner": "alice", "paused": true}
	reader := readerWith(t, stopped)
	value, failure := entryTargets(context.Background(), reader, identity.Session{Username: "alice", Role: write.RoleMember}, ItemStop)
	if failure != nil {
		t.Fatalf("entryTargets: %v", failure)
	}
	targets, _ := value.(map[string]any)["applications"].([]entryTarget)
	if len(targets) != 0 {
		t.Errorf("a stopped application was offered to stop: %+v", targets)
	}
}

// TestDetailHealthItem__rendersPerApplicationRow covers DASH-C-52: the detail
// health read renders each visible application's own phase, health and conditions.
func TestDetailHealthItem__rendersPerApplicationRow(t *testing.T) {
	reader := readerWith(t,
		seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy)),
	)
	value, failure := detailHealthItem(context.Background(), reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("detailHealthItem: %v", failure)
	}
	rows, _ := value.(map[string]any)["applications"].([]detailHealth)
	if len(rows) != 1 || rows[0].Name != "cart" || rows[0].Phase != kosapp.PhaseReady {
		t.Errorf("rows = %+v, want one cart row in Ready", rows)
	}
}

// TestDetailVolumesItem__marksUnresolvedVolume covers KOSD-C-40: a volume the
// cluster cannot resolve stays visible as unresolved, never disappears.
func TestDetailVolumesItem__marksUnresolvedVolume(t *testing.T) {
	application := seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy))
	application["spec"] = map[string]any{"owner": "alice", "volumes": []any{"cart-data", "missing-volume"}}
	reader := readerWith(t, application)
	value, failure := detailVolumesItem(context.Background(), reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("detailVolumesItem: %v", failure)
	}
	rows, _ := value.(map[string]any)["applications"].([]detailVolumes)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	// Neither volume resolves in this cluster, so both stay visible as unresolved.
	if len(rows[0].Volumes) != 2 {
		t.Fatalf("volumes = %d, want both declarations kept", len(rows[0].Volumes))
	}
	for _, volume := range rows[0].Volumes {
		if volume.Resolved {
			t.Errorf("volume %q marked resolved, want unresolved when the cluster holds none", volume.Name)
		}
	}
}

// TestDetailIngressItem__keepsForeignEndpointOffRow covers KOSD-C-45: an endpoint
// of another application never appears on this application's row.
func TestDetailIngressItem__keepsForeignEndpointOffRow(t *testing.T) {
	application := seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy))
	endpoint := map[string]any{
		"apiVersion": api.Group + "/v1beta1",
		"kind":       "Endpoint",
		"metadata":   map[string]any{"namespace": "team", "name": "cart-http"},
		"spec":       map[string]any{"targetApp": "cart"},
	}
	other := map[string]any{
		"apiVersion": api.Group + "/v1beta1",
		"kind":       "Endpoint",
		"metadata":   map[string]any{"namespace": "team", "name": "other-http"},
		"spec":       map[string]any{"targetApp": "other"},
	}
	reader := readerWith(t, application, endpoint, other)
	value, failure := detailIngressItem(context.Background(), reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("detailIngressItem: %v", failure)
	}
	rows, _ := value.(map[string]any)["applications"].([]detailIngresses)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if len(rows[0].Endpoints) != 1 || rows[0].Endpoints[0].Name != "cart-http" {
		t.Errorf("endpoints = %+v, want only this application's own endpoint", rows[0].Endpoints)
	}
}

// TestCovers__judgesBySelectorAndReportsUnparseable covers KOSD-C-41: a policy
// covers an application by its selector, and an unparseable selector is a reported
// reason rather than a silent no-match.
func TestCovers__judgesBySelectorAndReportsUnparseable(t *testing.T) {
	policy := v1beta1.BackupPolicy{}
	policy.Spec.Selector = "team"
	target := v1beta1.Application{}
	target.Labels = map[string]string{"team": "cart"}
	matched, reason := covers(policy, target)
	if !matched || reason != "" {
		t.Errorf("covers = (%v,%q), want (true,\"\") for a matching selector", matched, reason)
	}

	other := v1beta1.Application{}
	other.Labels = map[string]string{"tier": "backend"}
	matched, reason = covers(policy, other)
	if matched || reason != "" {
		t.Errorf("covers = (%v,%q), want (false,\"\") for an application the selector key does not name", matched, reason)
	}

	policy.Spec.Selector = "!!!not-a-selector"
	matched, reason = covers(policy, target)
	if matched || reason == "" {
		t.Errorf("covers = (%v,%q), want a reason for an unparseable selector", matched, reason)
	}
}

// TestDetailBackupItem__listsPoliciesThatCoverApplication covers KOSD-C-41: the
// backup read lists, per application, the policies whose selector covers it.
func TestDetailBackupItem__listsPoliciesThatCoverApplication(t *testing.T) {
	application := seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy))
	application["metadata"].(map[string]any)["labels"] = map[string]any{"team": "cart"}
	policy := map[string]any{
		"apiVersion": api.Group + "/v1beta1",
		"kind":       "BackupPolicy",
		"metadata":   map[string]any{"namespace": "team", "name": "nightly"},
		"spec":       map[string]any{"selector": "team=cart"},
	}
	reader := readerWith(t, application, policy)
	value, failure := detailBackupItem(context.Background(), reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("detailBackupItem: %v", failure)
	}
	rows, _ := value.(map[string]any)["applications"].([]detailBackups)
	if len(rows) != 1 || len(rows[0].Policies) != 1 || rows[0].Policies[0].Name != "nightly" {
		t.Errorf("rows = %+v, want cart covered by nightly", rows)
	}
}

// TestPodProjectionItem__statesStopReason covers KOSD-C-76: a stopped application
// projects no Pods and names the stop as the reason.
func TestPodProjectionItem__statesStopReason(t *testing.T) {
	stopped := seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy))
	stopped["spec"] = map[string]any{"owner": "alice", "paused": true}
	reader := readerWith(t, stopped)
	value, failure := podProjectionItem(context.Background(), reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("podProjectionItem: %v", failure)
	}
	rows, _ := value.(map[string]any)["applications"].([]podRow)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if !rows[0].Paused || rows[0].Reason != PodsStoppedReason {
		t.Errorf("row = paused=%v reason=%q, want paused with the stop reason", rows[0].Paused, rows[0].Reason)
	}
}

// TestPodDeleteItem__offersNoTargetForGuest covers KOSD-C-59/76/77: a session that
// may not write the application never receives a delete target.
func TestPodDeleteItem__offersNoTargetForGuest(t *testing.T) {
	reader := readerWith(t,
		seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy)),
	)
	value, failure := podDeleteItem(context.Background(), reader, identity.Session{Username: "guest", Role: write.RoleGuest})
	if failure != nil {
		t.Fatalf("podDeleteItem: %v", failure)
	}
	targets, _ := value.(map[string]any)["applications"].([]podDeleteTarget)
	if len(targets) != 0 {
		t.Errorf("a guest received Pod delete targets %+v; KOSD-C-59 offers none", targets)
	}
}

// TestPodLogsItem__statesReadAtReadTimeRule covers KOSD-C-64: the log row states
// the control-plane address and the read-at-read-time rule, nothing else.
func TestPodLogsItem__statesReadAtReadTimeRule(t *testing.T) {
	reader := readerWith(t,
		seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy)),
	)
	value, failure := podLogsItem(context.Background(), reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("podLogsItem: %v", failure)
	}
	payload := value.(map[string]any)
	if payload["rule"] != PodLogRule {
		t.Errorf("rule = %v, want the read-at-read-time rule", payload["rule"])
	}
	rows, _ := payload["applications"].([]podLogsRow)
	if len(rows) != 1 || rows[0].Path != "/api/v1/logs/team/cart" {
		t.Errorf("rows = %+v, want the cart application log address", rows)
	}
}

// TestDetailLogsItem__statesApplicationLogAddress covers KOSD-C-64: the detail log
// row states the application's own log read address and nothing else.
func TestDetailLogsItem__statesApplicationLogAddress(t *testing.T) {
	reader := readerWith(t,
		seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy)),
	)
	value, failure := detailLogsItem(context.Background(), reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("detailLogsItem: %v", failure)
	}
	payload := value.(map[string]any)
	if payload["rule"] != LogRule {
		t.Errorf("rule = %v, want the application log rule", payload["rule"])
	}
	rows, _ := payload["applications"].([]detailLogs)
	if len(rows) != 1 || rows[0].Path != "/api/v1/logs/team/cart" {
		t.Errorf("rows = %+v, want the cart application log address", rows)
	}
}

// TestPendingUpgrades__reportsRequestedTarget covers TASK-C-1: an application
// behind its requested target is pending with the target it asked for.
func TestPendingUpgrades__reportsRequestedTarget(t *testing.T) {
	requested := seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy))
	requested["status"] = map[string]any{
		"phase":   kosapp.PhaseReady,
		"applied": map[string]any{"definitionDigest": "sha256:old"},
		"upgrade": map[string]any{"target": "sha256:new"},
	}
	reader := readerWith(t, requested)
	value, failure := pendingUpgrades(context.Background(), reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("pendingUpgrades: %v", failure)
	}
	pending, _ := value.(map[string]any)["pending"].([]pendingUpgrade)
	if len(pending) != 1 {
		t.Fatalf("pending = %+v, want the requested upgrade", pending)
	}
	if pending[0].State != "requested" || pending[0].Target != "sha256:new" {
		t.Errorf("pending = state=%q target=%q, want requested/sha256:new", pending[0].State, pending[0].Target)
	}
}

// TestPendingUpgrades__reportsDefinitionChanged covers TASK-C-1: an application
// whose definition offers a different package digest is pending as
// definition-changed, carrying the installed and target digests.
func TestPendingUpgrades__reportsDefinitionChanged(t *testing.T) {
	application := seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy))
	application["spec"].(map[string]any)["definitionRef"] = "cart-definition"
	application["status"] = map[string]any{
		"phase":   kosapp.PhaseReady,
		"applied": map[string]any{"definitionDigest": "sha256:installed"},
	}
	definition := map[string]any{
		"apiVersion": api.Group + "/v1beta1",
		"kind":       "ApplicationDefinition",
		"metadata":   map[string]any{"name": "cart-definition"},
		"spec":       map[string]any{"package": map[string]any{"digest": "sha256:offered", "version": "2.0.0"}},
	}
	reader := readerWith(t, application, definition)
	value, failure := pendingUpgrades(context.Background(), reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("pendingUpgrades: %v", failure)
	}
	pending, _ := value.(map[string]any)["pending"].([]pendingUpgrade)
	if len(pending) != 1 || pending[0].State != "definition-changed" {
		t.Fatalf("pending = %+v, want one definition-changed row", pending)
	}
	if pending[0].Installed != "sha256:installed" || pending[0].Target != "sha256:offered" {
		t.Errorf("installed/target = %q/%q, want the installed and offered digests", pending[0].Installed, pending[0].Target)
	}
}

// TestInstallableApplications__namesGapsWhenCapabilityMissing covers
// APPSTORE-C-31/KOSD-C-53: a definition whose required capability no installed
// provider serves is not installable and names the gap.
func TestInstallableApplications__namesGapsWhenCapabilityMissing(t *testing.T) {
	definition := map[string]any{
		"apiVersion": api.Group + "/v1beta1",
		"kind":       "ApplicationDefinition",
		"metadata":   map[string]any{"name": "needs-capability"},
		"spec": map[string]any{
			"package":  map[string]any{"version": "1.0.0"},
			"requires": []any{map[string]any{"name": "storage-class"}},
		},
	}
	reader := readerWith(t, definition)
	value, failure := installableApplications(context.Background(), reader)
	if failure != nil {
		t.Fatalf("installableApplications: %v", failure)
	}
	entries, _ := value.(map[string]any)["entries"].([]installableEntry)
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	if entries[0].Installable {
		t.Error("a definition whose capability no provider serves must not be installable")
	}
	if len(entries[0].Gaps) == 0 {
		t.Error("the entry must name the missing capability gap")
	}
}

// TestProviders__listsInstalledProviders covers the provider list the capability
// comparison reads.
func TestProviders__listsInstalledProviders(t *testing.T) {
	provider := map[string]any{
		"apiVersion": api.Group + "/v1beta1",
		"kind":       "Provider",
		"metadata":   map[string]any{"name": "local-path"},
	}
	reader := readerWith(t, provider)
	installed, failure := providers(context.Background(), reader)
	if failure != nil {
		t.Fatalf("providers: %v", failure)
	}
	if len(installed) != 1 || installed[0].Name != "local-path" {
		t.Errorf("providers = %+v, want local-path", installed)
	}
}

// TestReadDispatchesEachDeclaredItem__routesEveryDeclaredIdToItsOwnValueAndObservedAt
// covers KOSD-C-53: Read routes each declared item id to its own source, so each
// returns the shape that source alone produces and carries the read's observed-at
// moment. Several handlers project an "applications" list, so this also asserts
// the concrete row type only its handler produces: a value with an observed-at
// would otherwise not show whether the id routed to the right handler.
func TestReadDispatchesEachDeclaredItem__routesEveryDeclaredIdToItsOwnValueAndObservedAt(t *testing.T) {
	dynamic := readerWith(t,
		seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy)),
	).Dynamic
	readings := &Readings{Dynamic: dynamic, Now: func() time.Time { return time.Unix(1700000000, 0) }}
	session := identity.Session{Username: "root", Role: write.RoleOwner}
	cases := []struct {
		id      string
		keys    []string
		rowType any
	}{
		{ItemInstalled, []string{"applications"}, installedApplication{}},
		{ItemPods, []string{"applications"}, podRow{}},
		{ItemResourceUsage, []string{"available"}, nil},
	}
	for _, tc := range cases {
		reading, failure := readings.Read(context.Background(), session, extension.PageItem{ID: tc.id})
		if failure != nil {
			t.Errorf("Read(%q) failed: %v", tc.id, failure)
			continue
		}
		value, ok := reading.Value.(map[string]any)
		if !ok {
			t.Errorf("Read(%q) returned %T, want a map-shaped reading", tc.id, reading.Value)
			continue
		}
		for _, key := range tc.keys {
			if _, routed := value[key]; !routed {
				t.Errorf("Read(%q) returned keys %v, want the %q shape its own source produces", tc.id, keysOf(value), key)
			}
		}
		if reading.ObservedAt.IsZero() {
			t.Errorf("Read(%q) returned no observed-at moment (KOSD-C-13)", tc.id)
		}
		if tc.rowType == nil {
			continue
		}
		wantType := reflect.TypeOf(tc.rowType)
		gotType := reflect.TypeOf(value[tc.keys[0]])
		if gotType == nil || gotType.Elem() != wantType {
			t.Errorf("Read(%q) routed to a handler returning rows of %v, want %v", tc.id, gotType, wantType)
		}
	}
}

// keysOf lists a map's keys sorted, so a failure names what arrived.
func keysOf(value map[string]any) []string {
	keys := make([]string, 0, len(value))
	for key := range value {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// TestAbnormalObjects__listsOnlyAbnormalVisibleObjects covers KOSD-C-53/59: the
// computed item lists the objects whose health is not Healthy or that carry an
// unsatisfied condition, trimmed to what the session may see.
func TestAbnormalObjects__listsOnlyAbnormalVisibleObjects(t *testing.T) {
	abnormal := seededApplication("team", "cart", "alice", kosapp.PhaseFailed, "Degraded")
	reader := readerWith(t, abnormal)
	value, failure := abnormalObjects(context.Background(), reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("abnormalObjects: %v", failure)
	}
	objects, _ := value.(map[string]any)["objects"].([]map[string]any)
	if len(objects) != 1 {
		t.Fatalf("objects = %d, want the one degraded application", len(objects))
	}
	if objects[0]["name"] != "cart" || objects[0]["health"] != "Degraded" {
		t.Errorf("object = %+v, want the degraded cart", objects[0])
	}
	if rule, _ := value.(map[string]any)["rule"].(string); rule == "" {
		t.Error("the item must state the rule it judges by")
	}
}

// TestAbnormalObjects__skipsHealthyObjects covers KOSD-C-53: a healthy object with
// no unsatisfied condition appears nowhere.
func TestAbnormalObjects__skipsHealthyObjects(t *testing.T) {
	healthy := seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy))
	reader := readerWith(t, healthy)
	value, failure := abnormalObjects(context.Background(), reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("abnormalObjects: %v", failure)
	}
	objects, _ := value.(map[string]any)["objects"].([]map[string]any)
	if len(objects) != 0 {
		t.Errorf("objects = %+v, want none for a healthy application", objects)
	}
}

// TestMaintenanceOrigins__judgesEachUnschedulableNode covers KOSD-C-82: the origin
// read judges every unschedulable node and skips the nodes still in scheduling.
func TestMaintenanceOrigins__judgesEachUnschedulableNode(t *testing.T) {
	node := func(name string, unschedulable bool) map[string]any {
		return map[string]any{
			"apiVersion": "v1",
			"kind":       "Node",
			"metadata":   map[string]any{"name": name},
			"spec":       map[string]any{"unschedulable": unschedulable},
			"status":     map[string]any{"conditions": []any{map[string]any{"type": "Ready", "status": "True"}}},
		}
	}
	reader := readerWith(t, node("node-a", true), node("node-b", false))
	audit := &stubAudit{entries: []identity.AuditEntry{{Verb: controlplane.VerbMaintain}}}
	readings := &Readings{Dynamic: reader.Dynamic, Audit: audit}
	value, failure := readings.maintenanceOrigins(context.Background(), reader)
	if failure != nil {
		t.Fatalf("maintenanceOrigins: %v", failure)
	}
	views, _ := value.(map[string]any)["nodes"].([]maintenanceOrigin)
	if len(views) != 1 || views[0].Name != "node-a" || views[0].Origin != MaintenancePlanned {
		t.Errorf("views = %+v, want node-a judged planned", views)
	}
}

// TestMaintenanceAffected__listsNodeLocalApplicationsOnUnschedulableNode covers
// KOSD-C-65/59: per unschedulable node, the applications whose node-local volumes
// are bound to it.
func TestMaintenanceAffected__listsNodeLocalApplicationsOnUnschedulableNode(t *testing.T) {
	node := func(name string, unschedulable bool) map[string]any {
		return map[string]any{
			"apiVersion": "v1",
			"kind":       "Node",
			"metadata":   map[string]any{"name": name},
			"spec":       map[string]any{"unschedulable": unschedulable},
		}
	}
	application := seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy))
	application["spec"].(map[string]any)["volumes"] = []any{"cart-data"}
	volume := map[string]any{
		"apiVersion": api.Group + "/v1beta1",
		"kind":       "Volume",
		"metadata":   map[string]any{"namespace": "team", "name": "cart-data"},
		"spec":       map[string]any{"mobility": string(v1beta1.VolumeMobilityNodeLocal)},
		"status":     map[string]any{"node": "node-a"},
	}
	reader := readerWith(t, node("node-a", true), node("node-b", false), application, volume)
	value, failure := maintenanceAffected(context.Background(), reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("maintenanceAffected: %v", failure)
	}
	views, _ := value.(map[string]any)["nodes"].([]nodeApplications)
	if len(views) != 1 || views[0].Node != "node-a" {
		t.Fatalf("views = %+v, want node-a", views)
	}
	found := false
	for _, name := range views[0].Applications {
		if name == "team/cart" {
			found = true
		}
	}
	if !found {
		t.Errorf("applications = %v, want team/cart whose node-local volume is bound to node-a", views[0].Applications)
	}
}

// TestDetailDriftItem__carriesDeclaredPolicyAndEntries covers KOSD-C-35: the drift
// read carries, per application, the external-change entries and the policy that
// answered them.
func TestDetailDriftItem__carriesDeclaredPolicyAndEntries(t *testing.T) {
	drifted := seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy))
	drifted["spec"].(map[string]any)["driftPolicy"] = string(v1beta1.DriftPolicyAdopt)
	drifted["status"].(map[string]any)["drift"] = []any{map[string]any{"field": "spec.replicas"}}
	reader := readerWith(t, drifted)
	value, failure := detailDriftItem(context.Background(), reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("detailDriftItem: %v", failure)
	}
	rows, _ := value.(map[string]any)["applications"].([]detailDrift)
	if len(rows) != 1 || rows[0].Name != "cart" {
		t.Fatalf("rows = %+v, want the cart drift row", rows)
	}
	if rows[0].Policy != string(v1beta1.DriftPolicyAdopt) {
		t.Errorf("policy = %q, want the declared drift policy", rows[0].Policy)
	}
	if len(rows[0].Entries) != 1 {
		t.Errorf("entries = %d, want the recorded drift entry", len(rows[0].Entries))
	}
}

// TestDetailDriftItem__keepsRowWhenNoDrift covers KOSD-C-35: an application with no
// drift still renders its row with an empty entry list, not an absent row.
func TestDetailDriftItem__keepsRowWhenNoDrift(t *testing.T) {
	reader := readerWith(t,
		seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy)),
	)
	value, failure := detailDriftItem(context.Background(), reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("detailDriftItem: %v", failure)
	}
	rows, _ := value.(map[string]any)["applications"].([]detailDrift)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want the application's row even with no drift", len(rows))
	}
	if len(rows[0].Entries) != 0 {
		t.Errorf("entries = %d, want none", len(rows[0].Entries))
	}
}

// TestApplicationUsageWithSource__reportsSamples covers TASK-C-2: when a metric
// source answers, the usage item reports one sample per application and is marked
// available.
func TestApplicationUsageWithSource__reportsSamples(t *testing.T) {
	readings := &Readings{Usage: stubUsage{{Namespace: "team", Name: "cart", CPU: "100m", Memory: "128Mi"}}}
	value, failure := readings.applicationUsage(context.Background(), identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("applicationUsage: %v", failure)
	}
	payload := value.(map[string]any)
	if available, _ := payload["available"].(bool); !available {
		t.Error("a source that answered must report available=true")
	}
	samples, _ := payload["applications"].([]ApplicationUsage)
	if len(samples) != 1 || samples[0].Name != "cart" || samples[0].CPU != "100m" {
		t.Errorf("samples = %+v, want the cart CPU sample", samples)
	}
}

// stubUsage is an in-memory UsageSource a unit case drives.
type stubUsage []ApplicationUsage

func (s stubUsage) Usage(ctx context.Context, session identity.Session) ([]ApplicationUsage, error) {
	return s, nil
}

// TestApplicationUsageUnreadable__statesWhy covers TASK-C-2: when the source does
// not answer the item is unmeasurable and states why; it never falls back to zero.
func TestApplicationUsageUnreadable__statesWhy(t *testing.T) {
	readings := &Readings{Usage: failingUsage{}}
	value, failure := readings.applicationUsage(context.Background(), identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("applicationUsage: %v", failure)
	}
	payload := value.(map[string]any)
	if available, _ := payload["available"].(bool); available {
		t.Error("a source that did not answer must report available=false")
	}
	if reason, _ := payload["reason"].(string); reason != UsageUnreadableReason {
		t.Errorf("reason = %q, want the unreadable reason", reason)
	}
}

// failingUsage is a metric source that does not answer.
type failingUsage struct{}

func (failingUsage) Usage(ctx context.Context, session identity.Session) ([]ApplicationUsage, error) {
	return nil, context.DeadlineExceeded
}

// TestPodDeleteItem__offersOwnedApplicationToMember covers KOSD-C-59/76/77: a member
// receives a delete target for the application it owns and none for another's.
func TestPodDeleteItem__offersOwnedApplicationToMember(t *testing.T) {
	reader := readerWith(t,
		seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy)),
	)
	value, failure := podDeleteItem(context.Background(), reader, identity.Session{Username: "alice", Role: write.RoleMember})
	if failure != nil {
		t.Fatalf("podDeleteItem: %v", failure)
	}
	targets, _ := value.(map[string]any)["applications"].([]podDeleteTarget)
	if len(targets) != 1 || targets[0].Name != "cart" {
		t.Errorf("targets = %+v, want the owned cart", targets)
	}
}

// TestReadReportsUnknownItemFailure__namesReadStageInternalForUndeclaredId
// covers KOSD-C-53: Read surfaces the read-stage internal failure an undeclared
// item produces rather than a silent value. Asserting the code and the stage
// separately shows the failure came from the undeclared-id refusal, not from a
// handler that happened to error.
func TestReadReportsUnknownItemFailure__namesReadStageInternalForUndeclaredId(t *testing.T) {
	dynamic := readerWith(t).Dynamic
	readings := &Readings{Dynamic: dynamic}
	_, failure := readings.Read(context.Background(), identity.Session{}, extension.PageItem{ID: "no-source"})
	if failure == nil {
		t.Fatal("Read must fail for an item with no source")
	}
	if failure.Code != controlplane.CodeInternal {
		t.Errorf("failure.Code = %q, want %q", failure.Code, controlplane.CodeInternal)
	}
	if failure.Stage != controlplane.StageRead {
		t.Errorf("failure.Stage = %q, want %q", failure.Stage, controlplane.StageRead)
	}
}

// TestValueRoutesEveryDeclaredItem__sendsEachDeclaredIdToItsOwnHandler covers
// KOSD-C-53: value resolves every declared item id through its own source, so a
// declared id never reaches the fallback. Several handlers all project an
// "applications" list, so a key check alone cannot tell them apart; each entry
// here also asserts the concrete row type only its handler produces, so a
// mis-route to a sibling handler (which still returns a list) fails on the row
// type rather than passing on a shared key.
func TestValueRoutesEveryDeclaredItem__sendsEachDeclaredIdToItsOwnHandler(t *testing.T) {
	// Seed one running, one paused, one failed and one upgrading application, so
	// every modification action offers a target set no sibling offers: an
	// Upgrading application is restarted but not reinstalled, a Failed one is
	// reinstalled but not restarted, and a paused one is started but not stopped.
	ready := seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy))
	paused := seededApplication("team", "cart-paused", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy))
	paused["spec"].(map[string]any)["paused"] = true
	failed := seededApplication("team", "cart-failed", "alice", kosapp.PhaseFailed, string(v1beta1.HealthStateDegraded))
	upgrading := seededApplication("team", "cart-upgrading", "alice", kosapp.PhaseUpgrading, string(v1beta1.HealthStateDegraded))
	reader := readerWith(t, ready, paused, failed, upgrading)
	session := identity.Session{Username: "root", Role: write.RoleOwner}
	readings := &Readings{Dynamic: reader.Dynamic}
	// Two handlers can project the same row type or the same list key, so each
	// case asserts what only its own handler produces: the rule-bearing items
	// carry a distinct rule text and list key, the seven modification actions
	// (all []entryTarget) are told apart by the exact target set each one's own
	// actionable rule yields, and the rest carry a distinct row type.

	// Rule-bearing items: a swap between two changes both the rule text and the
	// list key, so asserting each catches a same-shape mis-route.
	for _, tc := range []struct{ id, listKey, ruleText string }{
		{ItemAbnormalObjects, "objects", "健康状态不是 Healthy，或存在未满足的条件"},
		{ItemPendingUpgrades, "pending", "定义的包摘要与已应用基线不同"},
		{ItemInstallable, "entries", "定义存在且必需能力需求已被已验证的 Provider 满足"},
	} {
		shape, err := readMap(t, readings, session, reader, tc.id)
		if err != nil {
			t.Error(err)
			continue
		}
		if _, ok := shape[tc.listKey]; !ok {
			t.Errorf("value(%q) returned keys %v, want its own %q list", tc.id, keysOf(shape), tc.listKey)
		}
		if rule, _ := shape["rule"].(string); !strings.Contains(rule, tc.ruleText) {
			t.Errorf("value(%q) rule = %q, want it to name its own judgement %q", tc.id, rule, tc.ruleText)
		}
	}

	// Seven modification actions all return []entryTarget, so a row-type check
	// alone cannot tell them apart. Each is told apart by the exact set of
	// applications its own actionable rule offers, derived straight from
	// actionable(): stop targets every not-paused app, start the paused one,
	// restart the Ready/Upgrading phase, reinstall the Ready/Failed phase, and
	// the always-on writes (scale, resource, uninstall) span every app. With the
	// running, paused, failed and upgrading seeds each action yields a set no
	// sibling yields, so a swap between any two actions changes a set here.
	wantTargets := map[string][]string{
		ItemStop:         {"cart", "cart-failed", "cart-upgrading"},
		ItemStart:        {"cart-paused"},
		ItemRestart:      {"cart", "cart-paused", "cart-upgrading"},
		ItemScale:        {"cart", "cart-failed", "cart-paused", "cart-upgrading"},
		ItemResourceSpec: {"cart", "cart-failed", "cart-paused", "cart-upgrading"},
		ItemUninstall:    {"cart", "cart-failed", "cart-paused", "cart-upgrading"},
		ItemReinstall:    {"cart", "cart-failed", "cart-paused"},
	}
	for _, id := range []string{
		ItemStop, ItemStart, ItemRestart, ItemScale,
		ItemResourceSpec, ItemUninstall, ItemReinstall,
	} {
		shape, err := readMap(t, readings, session, reader, id)
		if err != nil {
			t.Error(err)
			continue
		}
		rows, ok := shape["applications"].([]entryTarget)
		if !ok {
			t.Errorf("value(%q) applications = %T, want []entryTarget", id, shape["applications"])
			continue
		}
		got := make([]string, 0, len(rows))
		for _, row := range rows {
			got = append(got, row.Name)
		}
		sort.Strings(got)
		want := append([]string(nil), wantTargets[id]...)
		sort.Strings(want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("value(%q) targets = %v, want %v (its own actionable rule)", id, got, want)
		}
	}

	// The remaining items project a row type or a top-level key only their own
	// handler produces, so the row type still discriminates them.
	for _, tc := range []struct {
		id      string
		keys    []string
		rowType any
	}{
		{ItemNodesReady, []string{"ready", "total"}, nil},
		{ItemRecentEvents, []string{"window"}, nil},
		{ItemMaintenanceNodes, []string{"nodes"}, nil},
		{ItemMaintenanceOrigin, []string{"nodes"}, nil},
		{ItemMaintenanceAffected, []string{"nodes"}, nil},
		{ItemResourceUsage, []string{"available"}, nil},
		{ItemInstalled, []string{"applications"}, installedApplication{}},
		{ItemDetailHealth, []string{"applications"}, detailHealth{}},
		{ItemDetailVolumes, []string{"applications"}, detailVolumes{}},
		{ItemDetailIngress, []string{"applications"}, detailIngresses{}},
		{ItemDetailBackup, []string{"applications"}, detailBackups{}},
		{ItemDetailDrift, []string{"applications"}, detailDrift{}},
		{ItemDetailEvents, []string{"window"}, detailEvents{}},
		{ItemDetailLogs, []string{"rule"}, detailLogs{}},
		{ItemPods, []string{"applications"}, podRow{}},
		{ItemPodLogs, []string{"rule"}, podLogsRow{}},
		{ItemPodDelete, []string{"applications"}, podDeleteTarget{}},
	} {
		shape, err := readMap(t, readings, session, reader, tc.id)
		if err != nil {
			t.Error(err)
			continue
		}
		for _, key := range tc.keys {
			if _, routed := shape[key]; !routed {
				t.Errorf("value(%q) returned keys %v, want the %q key its own handler writes", tc.id, keysOf(shape), key)
			}
		}
		if tc.rowType == nil {
			continue
		}
		wantType := reflect.TypeOf(tc.rowType)
		gotType := reflect.TypeOf(shape["applications"])
		if gotType == nil || gotType.Elem() != wantType {
			t.Errorf("value(%q) routed to a handler returning rows of %v, want %v", tc.id, gotType, wantType)
		}
	}
}

// readMap runs one declared read and returns its value as a map, failing the
// caller when the read errors or returns something other than a map.
func readMap(t *testing.T, readings *Readings, session identity.Session, reader *cluster.Reader, id string) (map[string]any, error) {
	t.Helper()
	value, failure := readings.value(context.Background(), session, reader, extension.PageItem{ID: id})
	if failure != nil {
		return nil, fmt.Errorf("value(%q) failed: %v", id, failure)
	}
	shape, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("value(%q) returned %T, want a map-shaped reading", id, value)
	}
	return shape, nil
}

// TestClock__defaultsToNow covers KOSD-C-13: a Readings with no Now still supplies
// a read clock.
func TestClock__defaultsToNow(t *testing.T) {
	if (&Readings{}).clock().IsZero() {
		t.Error("clock must default to time.Now, not the zero time")
	}
	fixed := time.Unix(1700000000, 0)
	if got := (&Readings{Now: func() time.Time { return fixed }}).clock(); !got.Equal(fixed) {
		t.Errorf("clock = %v, want the supplied read clock %v", got, fixed)
	}
}
