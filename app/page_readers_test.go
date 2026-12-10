package app

import (
	"context"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"

	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/api/v1beta1"
	kosapp "github.com/tsic404/kosd/pkg/app"
	"github.com/tsic404/kosd/pkg/controlplane"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/identity"
	"github.com/tsic404/kosd/pkg/pages/cluster"
)

// application builds one application the read cases shape: the owner and the
// visibility decide who reads it, and every status axis starts at Ready and
// Healthy.
func applicationAt(namespace, name, owner string, members []string, allowGuests bool) v1beta1.Application {
	return v1beta1.Application{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name, ResourceVersion: "7"},
		Spec: v1beta1.ApplicationSpec{
			Owner:      owner,
			Visibility: v1beta1.Visibility{Members: members, AllowGuests: allowGuests},
		},
		Status: v1beta1.ApplicationStatus{ObjectStatus: v1beta1.ObjectStatus{
			Phase:  kosapp.PhaseReady,
			Health: v1beta1.Health{State: v1beta1.HealthStateHealthy},
		}},
	}
}

// shop is the healthy application most cases read: lin owns it, mei is a named
// member and guests may see it.
func shop() v1beta1.Application {
	return applicationAt("home", "shop", "lin", []string{"mei"}, true)
}

// cart is a second application kai owns: only the Owner and kai see it.
func cart() v1beta1.Application {
	return applicationAt("home", "cart", "kai", nil, false)
}

// readWorld seeds one cluster the dispatch case reads every declared item
// from. It carries a cordoned node, an unhealthy object, a definition the shop
// application is behind, a node-local volume, an endpoint, a backup policy and
// one event inside the window.
func readWorld(t *testing.T) (*Readings, dynamic.Interface) {
	t.Helper()
	cluster := newCluster(t)
	storeNode(t, cluster, "node-a", true, false)
	storeNode(t, cluster, "node-b", false, true)
	storeDefinition(t, cluster, "shop", "sha256:shop-v1", "1.0.0")
	behind := shop()
	behind.Status.Applied = &v1beta1.AppliedState{DefinitionDigest: "sha256:shop-v0"}
	behind.Spec.DefinitionRef = "shop"
	behind.Spec.Volumes = []string{"data"}
	behind.Labels = map[string]string{"app": "shop"}
	storeApplication(t, cluster, behind)
	paused := cart()
	paused.Spec.Paused = true
	storeApplication(t, cluster, paused)
	storeVolume(t, cluster, v1beta1.Volume{
		ObjectMeta: metav1.ObjectMeta{Namespace: "home", Name: "data"},
		Spec:       v1beta1.VolumeSpec{Mobility: v1beta1.VolumeMobilityNodeLocal, Capacity: "10Gi"},
		Status:     v1beta1.VolumeStatus{ObjectStatus: v1beta1.ObjectStatus{Phase: "Bound", Health: v1beta1.Health{State: v1beta1.HealthStateHealthy}}, Node: "node-b"},
	})
	storeEndpoint(t, cluster, v1beta1.Endpoint{
		ObjectMeta: metav1.ObjectMeta{Namespace: "home", Name: "shop-web"},
		Spec:       v1beta1.EndpointSpec{Kind: v1beta1.EndpointKindHTTPHost, TargetApp: "shop", Host: "shop.test"},
	})
	storeBackupPolicy(t, cluster, v1beta1.BackupPolicy{
		ObjectMeta: metav1.ObjectMeta{Namespace: "home", Name: "nightly"},
		Spec:       v1beta1.BackupPolicySpec{Selector: "app=shop"},
	})
	storeEvent(t, cluster, "shop-degraded", "home", api.Group+"/v1beta1", "Application", "shop", readAt.Add(-10*time.Minute))
	return &Readings{Dynamic: cluster, Now: func() time.Time { return readAt }}, cluster
}

// readerFor builds the cluster reader a case reads through at the fixed
// observation moment.
func readerFor(objects dynamic.Interface) *cluster.Reader {
	return &cluster.Reader{Dynamic: objects, Now: func() time.Time { return readAt }}
}

// TestRead__DispatchesEachDeclaredItemToItsOwnProjection pins that every
// declared item reaches its own reader: the values are told apart by the
// projection keys and row types they carry, not merely by being non-empty.
func TestRead__DispatchesEachDeclaredItemToItsOwnProjection(t *testing.T) {
	readings, _ := readWorld(t)
	readings.Audit = &stubAudit{entries: []identity.AuditEntry{{Verb: controlplane.VerbMaintain}}}
	cases := []struct {
		name  string
		item  string
		check func(t *testing.T, value any)
	}{
		{name: "nodes ready counts readiness", item: ItemNodesReady, check: func(t *testing.T, value any) {
			got := value.(map[string]any)
			if got["ready"] != 1 || got["total"] != 2 {
				t.Fatalf("nodes ready = %v, want 1 of 2", got)
			}
			nodes := got["nodes"].([]nodeReadiness)
			if len(nodes) != 2 || nodes[0].Name != "node-a" || !nodes[0].Ready ||
				nodes[1].Name != "node-b" || nodes[1].Ready {
				t.Fatalf("nodes = %+v, want each node's own condition", nodes)
			}
		}},
		{name: "abnormal objects carries the rule and the objects", item: ItemAbnormalObjects, check: func(t *testing.T, value any) {
			got := value.(map[string]any)
			if got["rule"] != "健康状态不是 Healthy，或存在未满足的条件（KOSD-C-53）" {
				t.Fatalf("rule = %v, want the computed rule", got["rule"])
			}
			if _, ok := got["objects"]; !ok {
				t.Fatalf("value = %v, want an objects list", got)
			}
			if _, wrong := got["pending"]; wrong {
				t.Fatalf("value carries a pending list, so the item reached the upgrade reader")
			}
		}},
		{name: "pending upgrades carries the definition-changed row", item: ItemPendingUpgrades, check: func(t *testing.T, value any) {
			got := value.(map[string]any)
			if got["rule"] != "定义的包摘要与已应用基线不同，或应用正在升级（KOSD-C-53）" {
				t.Fatalf("rule = %v, want the upgrade rule", got["rule"])
			}
			pending := got["pending"].([]pendingUpgrade)
			if len(pending) != 1 || pending[0].Name != "shop" || pending[0].State != "definition-changed" ||
				pending[0].Target != "sha256:shop-v1" || pending[0].Version != "1.0.0" {
				t.Fatalf("pending = %+v, want shop behind its definition", pending)
			}
			if _, wrong := got["objects"]; wrong {
				t.Fatalf("value carries an objects list, so the item reached the abnormal reader")
			}
		}},
		{name: "recent events keeps the window and the event", item: ItemRecentEvents, check: func(t *testing.T, value any) {
			got := value.(map[string]any)
			if got["window"] != controlplane.EventWindow.String() {
				t.Fatalf("window = %v, want %s", got["window"], controlplane.EventWindow)
			}
			events := got["events"].([]controlplane.Event)
			if len(events) != 1 || events[0].Name != "shop-degraded" {
				t.Fatalf("events = %+v, want the one inside the window", events)
			}
		}},
		{name: "maintenance nodes lists the cordoned node", item: ItemMaintenanceNodes, check: func(t *testing.T, value any) {
			nodes := value.(map[string]any)["nodes"].([]nodeReadiness)
			if len(nodes) != 1 || nodes[0].Name != "node-b" || nodes[0].Ready {
				t.Fatalf("nodes = %+v, want node-b with its own condition", nodes)
			}
		}},
		{name: "maintenance origin judges the cordon record", item: ItemMaintenanceOrigin, check: func(t *testing.T, value any) {
			nodes := value.(map[string]any)["nodes"].([]maintenanceOrigin)
			if len(nodes) != 1 || nodes[0].Name != "node-b" || nodes[0].Origin != MaintenancePlanned {
				t.Fatalf("nodes = %+v, want node-b judged planned", nodes)
			}
		}},
		{name: "maintenance affected groups the node-local application", item: ItemMaintenanceAffected, check: func(t *testing.T, value any) {
			nodes := value.(map[string]any)["nodes"].([]nodeApplications)
			if len(nodes) != 1 || nodes[0].Node != "node-b" || len(nodes[0].Applications) != 1 ||
				nodes[0].Applications[0] != "home/shop" {
				t.Fatalf("nodes = %+v, want shop affected through its node-local volume", nodes)
			}
		}},
		{name: "installed applications renders the object facts", item: ItemInstalled, check: func(t *testing.T, value any) {
			rows := value.(map[string]any)["applications"].([]installedApplication)
			if len(rows) != 2 || rows[0].Name != "cart" || !rows[0].Paused || rows[1].Name != "shop" {
				t.Fatalf("rows = %+v, want both visible applications", rows)
			}
		}},
		{name: "installable applications renders the catalogue entry", item: ItemInstallable, check: func(t *testing.T, value any) {
			rows := value.(map[string]any)["entries"].([]installableEntry)
			if len(rows) != 1 || rows[0].Name != "shop" || !rows[0].Installable {
				t.Fatalf("rows = %+v, want the installable definition", rows)
			}
		}},
		{name: "resource usage states the absent metric source", item: ItemResourceUsage, check: func(t *testing.T, value any) {
			got := value.(map[string]any)
			if got["available"] != false || got["reason"] != UsageUnavailableReason {
				t.Fatalf("usage = %v, want the unavailable reason", got)
			}
			if _, wrong := got["applications"]; wrong {
				t.Fatalf("usage = %v, want no sample list without a source", got)
			}
		}},
		{name: "stop targets the running application", item: ItemStop, check: targetNames([]string{"shop"})},
		{name: "start targets the paused application", item: ItemStart, check: targetNames([]string{"cart"})},
		{name: "restart targets the ready applications", item: ItemRestart, check: targetNames([]string{"cart", "shop"})},
		{name: "scale targets both actionable applications", item: ItemScale, check: targetNames([]string{"cart", "shop"})},
		{name: "resource spec targets both actionable applications", item: ItemResourceSpec, check: targetNames([]string{"cart", "shop"})},
		{name: "uninstall targets both actionable applications", item: ItemUninstall, check: targetNames([]string{"cart", "shop"})},
		{name: "reinstall targets the ready applications", item: ItemReinstall, check: targetNames([]string{"cart", "shop"})},
		{name: "detail health renders the health rows", item: ItemDetailHealth, check: func(t *testing.T, value any) {
			rows := value.(map[string]any)["applications"].([]detailHealth)
			if len(rows) != 2 || rows[0].Name != "cart" || rows[1].Phase != kosapp.PhaseReady {
				t.Fatalf("rows = %+v, want each application's own health", rows)
			}
		}},
		{name: "detail volumes renders the declared volume", item: ItemDetailVolumes, check: func(t *testing.T, value any) {
			rows := value.(map[string]any)["applications"].([]detailVolumes)
			if len(rows) != 2 || len(rows[1].Volumes) != 1 || rows[1].Volumes[0].Name != "data" ||
				!rows[1].Volumes[0].Resolved || rows[1].Volumes[0].Node != "node-b" {
				t.Fatalf("rows = %+v, want the resolved node-local volume", rows)
			}
		}},
		{name: "detail ingress renders the endpoint", item: ItemDetailIngress, check: func(t *testing.T, value any) {
			rows := value.(map[string]any)["applications"].([]detailIngresses)
			if len(rows) != 2 || len(rows[1].Endpoints) != 1 || rows[1].Endpoints[0].Name != "shop-web" ||
				rows[1].Endpoints[0].Host != "shop.test" {
				t.Fatalf("rows = %+v, want the endpoint that targets shop", rows)
			}
			if len(rows[0].Endpoints) != 0 {
				t.Fatalf("cart endpoints = %+v, want none", rows[0].Endpoints)
			}
		}},
		{name: "detail backup renders the covering policy", item: ItemDetailBackup, check: func(t *testing.T, value any) {
			rows := value.(map[string]any)["applications"].([]detailBackups)
			if len(rows) != 2 || len(rows[1].Policies) != 1 || rows[1].Policies[0].Name != "nightly" {
				t.Fatalf("rows = %+v, want the policy whose selector covers shop", rows)
			}
			if len(rows[0].Policies) != 0 {
				t.Fatalf("cart policies = %+v, want none", rows[0].Policies)
			}
		}},
		{name: "detail drift renders the application record", item: ItemDetailDrift, check: func(t *testing.T, value any) {
			rows := value.(map[string]any)["applications"].([]detailDrift)
			if len(rows) != 2 || rows[1].Name != "shop" || rows[1].Entries == nil {
				t.Fatalf("rows = %+v, want an entry list even with no drift", rows)
			}
		}},
		{name: "detail events groups the event under its application", item: ItemDetailEvents, check: func(t *testing.T, value any) {
			got := value.(map[string]any)
			if got["window"] != controlplane.EventWindow.String() {
				t.Fatalf("window = %v, want %s", got["window"], controlplane.EventWindow)
			}
			rows := got["applications"].([]detailEvents)
			if len(rows) != 2 || len(rows[1].Events) != 1 || rows[1].Events[0].Name != "shop-degraded" {
				t.Fatalf("rows = %+v, want shop's event grouped under it", rows)
			}
		}},
		{name: "detail logs names the per-application read", item: ItemDetailLogs, check: func(t *testing.T, value any) {
			got := value.(map[string]any)
			if got["rule"] != LogRule {
				t.Fatalf("rule = %v, want the log rule", got["rule"])
			}
			rows := got["applications"].([]detailLogs)
			if len(rows) != 2 || rows[1].Path != "/api/v1/logs/home/shop" {
				t.Fatalf("rows = %+v, want shop's log address", rows)
			}
		}},
		{name: "pods renders the projection address and stop marker", item: ItemPods, check: func(t *testing.T, value any) {
			rows := value.(map[string]any)["applications"].([]podRow)
			if len(rows) != 2 || rows[0].Name != "cart" || rows[0].Reason != PodsStoppedReason ||
				rows[1].Path != "/api/v1/pods/home/shop" || rows[1].Reason != "" {
				t.Fatalf("rows = %+v, want each application's projection and stop marker", rows)
			}
		}},
		{name: "pod logs names the per-application read", item: ItemPodLogs, check: func(t *testing.T, value any) {
			got := value.(map[string]any)
			if got["rule"] != PodLogRule {
				t.Fatalf("rule = %v, want the pod log rule", got["rule"])
			}
			rows := got["applications"].([]podLogsRow)
			if len(rows) != 2 || rows[1].Path != "/api/v1/logs/home/shop" {
				t.Fatalf("rows = %+v, want shop's log address", rows)
			}
		}},
		{name: "pod delete targets the running application", item: ItemPodDelete, check: func(t *testing.T, value any) {
			rows := value.(map[string]any)["applications"].([]podDeleteTarget)
			if len(rows) != 1 || rows[0].Name != "shop" {
				t.Fatalf("rows = %+v, want shop alone", rows)
			}
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			reading, failure := readings.Read(context.Background(), ownerSession, extension.PageItem{ID: testCase.item})
			if failure != nil {
				t.Fatalf("read %q: %s (%s)", testCase.item, failure.Message, failure.Code)
			}
			if !reading.ObservedAt.Equal(readAt) {
				t.Fatalf("observedAt = %s, want %s", reading.ObservedAt, readAt)
			}
			testCase.check(t, reading.Value)
		})
	}
}

// targetNames asserts the exact set of applications one entry offers.
func targetNames(want []string) func(t *testing.T, value any) {
	return func(t *testing.T, value any) {
		rows := value.(map[string]any)["applications"].([]entryTarget)
		got := make([]string, 0, len(rows))
		for _, row := range rows {
			got = append(got, row.Name)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("targets = %v, want %v", got, want)
		}
	}
}

// TestRead__FailsForAnItemWithoutASource pins that an undeclared identity is a
// readable failure that names the item, not an empty value.
func TestRead__FailsForAnItemWithoutASource(t *testing.T) {
	readings := &Readings{Dynamic: newCluster(t)}
	failure := readFailureOf(t, readings, ownerSession, "no-such-item")
	if failure.Code != controlplane.CodeInternal || failure.Stage != controlplane.StageRead ||
		failure.SideEffects != controlplane.SideEffectsNone || !strings.Contains(failure.Message, "no-such-item") {
		t.Fatalf("failure = %+v, want an internal read failure naming the item", failure)
	}
}

// TestRead__ReportsTheConfiguredReadMoment pins KOSD-C-13: the moment the
// reader was given is the one the reading carries.
func TestRead__ReportsTheConfiguredReadMoment(t *testing.T) {
	readings := &Readings{Dynamic: newCluster(t), Now: func() time.Time { return readAt }}
	reading, failure := readings.Read(context.Background(), ownerSession, extension.PageItem{ID: ItemNodesReady})
	if failure != nil {
		t.Fatalf("read: %s (%s)", failure.Message, failure.Code)
	}
	if !reading.ObservedAt.Equal(readAt) {
		t.Fatalf("observedAt = %s, want %s", reading.ObservedAt, readAt)
	}
}

// TestNodesReady__CountsOnlyNodesCarryingAReadyCondition pins KOSD-C-65: a node
// without the condition is not ready, and the rows are ordered by name.
func TestNodesReady__CountsOnlyNodesCarryingAReadyCondition(t *testing.T) {
	cluster := newCluster(t)
	storeNode(t, cluster, "node-b", false, false)
	storeNode(t, cluster, "node-a", true, false)
	storeNode(t, cluster, "node-c", false, false)
	value, failure := nodesReady(context.Background(), readerFor(cluster))
	if failure != nil {
		t.Fatalf("nodes-ready: %s", failure.Message)
	}
	got := value.(map[string]any)
	if got["ready"] != 1 || got["total"] != 3 {
		t.Fatalf("ready = %v of %v, want 1 of 3", got["ready"], got["total"])
	}
	nodes := got["nodes"].([]nodeReadiness)
	if nodes[0].Name != "node-a" || !nodes[0].Ready || nodes[1].Name != "node-b" || nodes[1].Ready {
		t.Fatalf("nodes = %+v, want name order and each condition", nodes)
	}
}

// TestAbnormalObjects__FindsUnhealthyObjectsAndTrimsInvisibleApplications pins
// KOSD-C-53 and KOSD-C-59: the rule finds the unhealthy application and
// volume, a healthy object and an application the session may not see stay out,
// and the rows are ordered by kind, namespace and name.
func TestAbnormalObjects__FindsUnhealthyObjectsAndTrimsInvisibleApplications(t *testing.T) {
	cluster := newCluster(t)
	degraded := shop()
	degraded.Status.Health.State = v1beta1.HealthStateDegraded
	degraded.Status.Conditions = []metav1.Condition{{Type: "Reconciled", Status: metav1.ConditionFalse, Reason: "RenderFailed"}}
	storeApplication(t, cluster, degraded)
	storeApplication(t, cluster, cart())
	storeVolume(t, cluster, v1beta1.Volume{
		ObjectMeta: metav1.ObjectMeta{Namespace: "home", Name: "data"},
		Status:     v1beta1.VolumeStatus{ObjectStatus: v1beta1.ObjectStatus{Health: v1beta1.Health{State: v1beta1.HealthStateHealthy}}},
	})
	lost := v1beta1.Volume{
		ObjectMeta: metav1.ObjectMeta{Namespace: "home", Name: "lost"},
		Status:     v1beta1.VolumeStatus{ObjectStatus: v1beta1.ObjectStatus{Health: v1beta1.Health{State: v1beta1.HealthStateUnavailable}}},
	}
	storeVolume(t, cluster, lost)
	readings := &Readings{Dynamic: cluster}
	value, failure := readings.value(context.Background(), namedMemberSession, readerFor(cluster), extension.PageItem{ID: ItemAbnormalObjects})
	if failure != nil {
		t.Fatalf("abnormal-objects: %s", failure.Message)
	}
	objects := value.(map[string]any)["objects"].([]map[string]any)
	if len(objects) != 2 {
		t.Fatalf("objects = %v, want the degraded application and the unavailable volume", objects)
	}
	if objects[0]["kind"] != "Application" || objects[0]["name"] != "shop" ||
		objects[0]["health"] != string(v1beta1.HealthStateDegraded) {
		t.Fatalf("objects = %v, want shop's degraded application first", objects)
	}
	if objects[1]["kind"] != "Volume" || objects[1]["name"] != "lost" ||
		objects[1]["health"] != string(v1beta1.HealthStateUnavailable) {
		t.Fatalf("objects = %v, want the unavailable volume second", objects)
	}
}

// TestPendingUpgrades__ReportsEveryUnsettledStateAndSkipsTheSettledOnes pins
// KOSD-C-53's upgrade rule: in-progress, definition-changed and requested are
// pending with their target, while a rolled-back or settled target is not.
func TestPendingUpgrades__ReportsEveryUnsettledStateAndSkipsTheSettledOnes(t *testing.T) {
	cluster := newCluster(t)
	storeDefinition(t, cluster, "shop", "sha256:shop-v2", "2.0.0")
	storeDefinition(t, cluster, "quiet", "sha256:quiet-v1", "1.0.0")

	definitionChanged := shop()
	definitionChanged.Spec.DefinitionRef = "shop"
	definitionChanged.Status.Applied = &v1beta1.AppliedState{DefinitionDigest: "sha256:shop-v1"}
	storeApplication(t, cluster, definitionChanged)

	inProgress := applicationAt("home", "upgrading", "lin", nil, false)
	inProgress.Status.Phase = kosapp.PhaseUpgrading
	inProgress.Status.Upgrade = &v1beta1.UpgradeStatus{Target: "sha256:upgrading-v2"}
	storeApplication(t, cluster, inProgress)

	requested := applicationAt("home", "requested", "lin", nil, false)
	requested.Status.Applied = &v1beta1.AppliedState{DefinitionDigest: "sha256:requested-v1"}
	requested.Status.Upgrade = &v1beta1.UpgradeStatus{Target: "sha256:requested-v2"}
	storeApplication(t, cluster, requested)

	rolledBack := applicationAt("home", "rolled-back", "lin", nil, false)
	rolledBack.Status.Upgrade = &v1beta1.UpgradeStatus{Target: "sha256:rolled-back-v2", RolledBack: true}
	storeApplication(t, cluster, rolledBack)

	settled := applicationAt("home", "settled", "lin", nil, false)
	settled.Status.Applied = &v1beta1.AppliedState{DefinitionDigest: "sha256:settled-v2"}
	settled.Status.Upgrade = &v1beta1.UpgradeStatus{Target: "sha256:settled-v2"}
	storeApplication(t, cluster, settled)

	unknownDefinition := applicationAt("home", "unknown", "lin", nil, false)
	unknownDefinition.Spec.DefinitionRef = "missing"
	unknownDefinition.Status.Applied = &v1beta1.AppliedState{DefinitionDigest: "sha256:unknown-v1"}
	storeApplication(t, cluster, unknownDefinition)

	upToDate := applicationAt("home", "quiet-app", "lin", nil, false)
	upToDate.Spec.DefinitionRef = "quiet"
	upToDate.Status.Applied = &v1beta1.AppliedState{DefinitionDigest: "sha256:quiet-v1"}
	storeApplication(t, cluster, upToDate)

	readings := &Readings{Dynamic: cluster}
	reading, failure := readings.Read(context.Background(), ownerSession, extension.PageItem{ID: ItemPendingUpgrades})
	if failure != nil {
		t.Fatalf("pending-upgrades: %s", failure.Message)
	}
	pending := reading.Value.(map[string]any)["pending"].([]pendingUpgrade)
	states := make(map[string]pendingUpgrade, len(pending))
	for _, row := range pending {
		states[row.Name] = row
	}
	if got := states["shop"]; got.State != "definition-changed" || got.Target != "sha256:shop-v2" ||
		got.Version != "2.0.0" || got.Installed != "sha256:shop-v1" {
		t.Fatalf("shop = %+v, want the definition-changed row", got)
	}
	if got := states["upgrading"]; got.State != "in-progress" || got.Target != "sha256:upgrading-v2" {
		t.Fatalf("upgrading = %+v, want the in-progress row", got)
	}
	if got := states["requested"]; got.State != "requested" || got.Target != "sha256:requested-v2" {
		t.Fatalf("requested = %+v, want the requested row", got)
	}
	for _, name := range []string{"rolled-back", "settled", "missing", "quiet"} {
		if _, found := states[name]; found {
			t.Fatalf("%s is pending, want a settled, rolled-back or unknown-definition application left out", name)
		}
	}
}

// TestRecentEvents__KeepsOnlyTheWindowNewestFirstAndTrimsByVisibility pins
// KOSD-AC-59 and KOSD-C-59: an out-of-window event is absent, the newest comes
// first, and an event about an invisible application stays hidden.
func TestRecentEvents__KeepsOnlyTheWindowNewestFirstAndTrimsByVisibility(t *testing.T) {
	cluster := newCluster(t)
	storeApplication(t, cluster, shop())
	storeApplication(t, cluster, cart())
	storeEvent(t, cluster, "old", "home", "v1", "Node", "node-a", readAt.Add(-2*time.Hour))
	storeEvent(t, cluster, "shop-event", "home", api.Group+"/v1beta1", "Application", "shop", readAt.Add(-20*time.Minute))
	storeEvent(t, cluster, "cart-event", "home", api.Group+"/v1beta1", "Application", "cart", readAt.Add(-10*time.Minute))
	readings := &Readings{Dynamic: cluster, Now: func() time.Time { return readAt }}
	value, failure := readings.value(context.Background(), namedMemberSession, readerFor(cluster), extension.PageItem{ID: ItemRecentEvents})
	if failure != nil {
		t.Fatalf("recent-events: %s", failure.Message)
	}
	got := value.(map[string]any)
	events := got["events"].([]controlplane.Event)
	if len(events) != 1 || events[0].Name != "shop-event" {
		t.Fatalf("events = %+v, want only the visible in-window event", events)
	}
	if got["window"] != "1h0m0s" {
		t.Fatalf("window = %v, want 1h0m0s", got["window"])
	}
}

// TestInstalledApplications__RendersTheObjectFactsAndKeepsAnUninstallingRow
// pins KOSD-C-33, KOSD-C-59 and KOSD-AC-61: the row carries the object's own
// fields, and an uninstalling application stays visible to its owner.
func TestInstalledApplications__RendersTheObjectFactsAndKeepsAnUninstallingRow(t *testing.T) {
	cluster := newCluster(t)
	replicas := int32(2)
	application := shop()
	application.Spec.Replicas = &replicas
	application.Status.Phase = kosapp.PhaseUninstalling
	application.Status.Conditions = []metav1.Condition{{Type: "Reconciled", Status: metav1.ConditionTrue}}
	application.Status.Uninstall = &v1beta1.UninstallStatus{Blocked: []v1beta1.ObjectRef{{Kind: "Volume", Namespace: "home", Name: "data"}}}
	storeApplication(t, cluster, application)
	storeApplication(t, cluster, cart())
	readings := &Readings{Dynamic: cluster}
	reading, failure := readings.Read(context.Background(), owningMemberSession, extension.PageItem{ID: ItemInstalled})
	if failure != nil {
		t.Fatalf("installed: %s", failure.Message)
	}
	rows := reading.Value.(map[string]any)["applications"].([]installedApplication)
	if len(rows) != 1 {
		t.Fatalf("rows = %+v, want the owning member's one application", rows)
	}
	row := rows[0]
	if row.Name != "shop" || row.Owner != "lin" || row.Phase != kosapp.PhaseUninstalling ||
		row.Health != string(v1beta1.HealthStateHealthy) || row.Replicas == nil || *row.Replicas != 2 ||
		len(row.Conditions) != 1 || row.Uninstall == nil || len(row.Uninstall.Blocked) != 1 {
		t.Fatalf("row = %+v, want the application's own facts", row)
	}
}

// TestInstallableApplications__NamesMissingCapabilitiesAndInvalidRequirements
// pins APPSTORE-C-31: an entry the providers cannot serve is not installable
// and names the gap, a served one is installable, and an invalid requirement is
// reported instead of guessed.
func TestInstallableApplications__NamesMissingCapabilitiesAndInvalidRequirements(t *testing.T) {
	cluster := newCluster(t)
	storeWithRequirement := func(name string, requirements []v1beta1.CapabilityRequirement) {
		store(t, cluster, kernelClass(t, "ApplicationDefinition"),
			api.Group+"/"+v1beta1.GroupVersion.Version, "ApplicationDefinition",
			&v1beta1.ApplicationDefinition{
				ObjectMeta: metav1.ObjectMeta{Name: name},
				Spec: v1beta1.ApplicationDefinitionSpec{
					Package:  v1beta1.PackageIdentity{Digest: "sha256:" + name, Version: "1.0.0"},
					Requires: requirements,
				},
			})
	}
	storeWithRequirement("plain", nil)

	storeWithRequirement("storage", []v1beta1.CapabilityRequirement{{Name: "storage.volume", Version: ">=v1"}})
	storeWithRequirement("gpu", []v1beta1.CapabilityRequirement{{Name: "accelerator.gpu"}})
	storeWithRequirement("broken", []v1beta1.CapabilityRequirement{{Name: ""}})
	storeProvider(t, cluster, v1beta1.Provider{Status: v1beta1.ProviderStatus{
		EffectiveCapabilities: []v1beta1.ProviderCapability{{Name: "storage.volume", Version: "v1"}},
		Capabilities:          []v1beta1.ProviderCapabilityResult{{Name: "storage.volume", Version: "v1", State: "Verified"}},
	}})

	readings := &Readings{Dynamic: cluster}
	reading, failure := readings.Read(context.Background(), ownerSession, extension.PageItem{ID: ItemInstallable})
	if failure != nil {
		t.Fatalf("installable: %s", failure.Message)
	}
	got := reading.Value.(map[string]any)
	if got["rule"] != "定义存在且必需能力需求已被已验证的 Provider 满足（KOSD-C-53）" {
		t.Fatalf("rule = %v, want the catalogue rule", got["rule"])
	}
	rows := got["entries"].([]installableEntry)
	indexed := make(map[string]installableEntry, len(rows))
	for _, row := range rows {
		indexed[row.Name] = row
	}
	if len(rows) != 4 {
		t.Fatalf("entries = %+v, want every definition", rows)
	}
	if !indexed["plain"].Installable || !indexed["storage"].Installable {
		t.Fatalf("plain/storage = %+v, want both installable", indexed)
	}
	if indexed["gpu"].Installable || len(indexed["gpu"].Gaps) != 1 ||
		indexed["gpu"].Gaps[0].Kind != "missing" || indexed["gpu"].Gaps[0].Requirement != "accelerator.gpu" {
		t.Fatalf("gpu = %+v, want the missing capability named", indexed["gpu"])
	}
	if !strings.Contains(indexed["broken"].Invalid, "能力需求无法判定") {
		t.Fatalf("broken = %+v, want the invalid requirement reported", indexed["broken"])
	}
}

// TestApplicationUsage__StatesAnAbsentOrFailingSourceAndReportsSamples pins
// TASK-C-2: no source and a failing source are unmeasurable with a reason, and
// a connected source reports what it answered, never a zero.
func TestApplicationUsage__StatesAnAbsentOrFailingSourceAndReportsSamples(t *testing.T) {
	session := identity.Session{}
	cases := []struct {
		name   string
		usage  UsageSource
		reason string
		rows   []ApplicationUsage
	}{
		{name: "no source", usage: nil, reason: UsageUnavailableReason},
		{name: "a failing source", usage: &stubUsage{err: context.DeadlineExceeded}, reason: UsageUnreadableReason},
		{name: "a source without samples", usage: &stubUsage{}},
		{name: "a connected source", usage: &stubUsage{samples: []ApplicationUsage{{Namespace: "home", Name: "shop", CPU: "100m"}}},
			rows: []ApplicationUsage{{Namespace: "home", Name: "shop", CPU: "100m"}}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			value, failure := (&Readings{Usage: testCase.usage}).applicationUsage(context.Background(), session)
			if failure != nil {
				t.Fatalf("usage: %s", failure.Message)
			}
			got := value.(map[string]any)
			if testCase.reason != "" {
				if got["available"] != false || got["reason"] != testCase.reason {
					t.Fatalf("usage = %v, want %q", got, testCase.reason)
				}
				if _, wrong := got["applications"]; wrong {
					t.Fatalf("usage = %v, want no number at any level", got)
				}
				return
			}
			if got["available"] != true {
				t.Fatalf("usage = %v, want an available source", got)
			}
			rows := got["applications"].([]ApplicationUsage)
			if len(rows) != len(testCase.rows) {
				t.Fatalf("rows = %+v, want %+v", rows, testCase.rows)
			}
			if len(rows) == 1 && rows[0] != testCase.rows[0] {
				t.Fatalf("row = %+v, want %+v", rows[0], testCase.rows[0])
			}
		})
	}
}

// TestEntryTargets__HidesApplicationsTheSessionMayNotWrite pins KOSD-C-59: the
// owning Member receives only its own application, while the Owner receives
// every one and a Guest none.
func TestEntryTargets__HidesApplicationsTheSessionMayNotWrite(t *testing.T) {
	cluster := newCluster(t)
	storeApplication(t, cluster, shop())
	storeApplication(t, cluster, cart())
	readings := &Readings{Dynamic: cluster}
	cases := []struct {
		name    string
		session identity.Session
		want    []string
	}{
		{name: "the global Owner writes both", session: ownerSession, want: []string{"cart", "shop"}},
		{name: "the owning Member writes its own", session: owningMemberSession, want: []string{"shop"}},
		{name: "a named non-owning Member writes none", session: namedMemberSession},
		{name: "a Guest writes none", session: guestSession},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			value, failure := readings.value(context.Background(), testCase.session, readerFor(cluster), extension.PageItem{ID: ItemScale})
			if failure != nil {
				t.Fatalf("scale: %s", failure.Message)
			}
			rows := value.(map[string]any)["applications"].([]entryTarget)
			names := make([]string, 0, len(rows))
			for _, row := range rows {
				names = append(names, row.Name)
			}
			if strings.Join(names, ",") != strings.Join(testCase.want, ",") {
				t.Fatalf("targets = %v, want %v", names, testCase.want)
			}
		})
	}
}

// TestEntryTargets__StartsFromTheSpecAndTheProjection pins KOSD-C-67: a target
// carries the replica count, the resources and the version precondition the
// entry writes, plus the reconciler's unrestricted marker and LimitRange.
func TestEntryTargets__StartsFromTheSpecAndTheProjection(t *testing.T) {
	cluster := newCluster(t)
	replicas := int32(4)
	application := shop()
	application.Spec.Replicas = &replicas
	application.Spec.Resources = &v1beta1.ResourceRequirements{Limits: v1beta1.ResourceList{CPU: "2", Memory: "1Gi"}}
	application.Status.Resources = &v1beta1.ResourceStatus{Unlimited: false, LimitRange: "team-defaults"}
	storeApplication(t, cluster, application)
	readings := &Readings{Dynamic: cluster}
	value, failure := readings.value(context.Background(), owningMemberSession, readerFor(cluster), extension.PageItem{ID: ItemResourceSpec})
	if failure != nil {
		t.Fatalf("resource spec: %s", failure.Message)
	}
	rows := value.(map[string]any)["applications"].([]entryTarget)
	if len(rows) != 1 {
		t.Fatalf("targets = %+v, want one", rows)
	}
	row := rows[0]
	if row.Replicas == nil || *row.Replicas != 4 || row.Resources == nil || row.Resources.Limits.CPU != "2" ||
		row.Unlimited || row.LimitRange != "team-defaults" || row.ResourceVersion != "7" {
		t.Fatalf("target = %+v, want the spec and projection values", row)
	}
}

// TestDetailHealthItem__RendersEachVisibleApplicationsOwnHealth pins
// DASH-C-52 and KOSD-C-59: the row carries the application's own phase, health,
// conditions, pause marker and replicas, and an invisible application has none.
func TestDetailHealthItem__RendersEachVisibleApplicationsOwnHealth(t *testing.T) {
	cluster := newCluster(t)
	replicas := int32(1)
	application := shop()
	application.Spec.Replicas = &replicas
	application.Spec.Paused = true
	application.Status.Health.State = v1beta1.HealthStateDegraded
	application.Status.Conditions = []metav1.Condition{{Type: "Reconciled", Status: metav1.ConditionFalse, Reason: "RenderFailed"}}
	storeApplication(t, cluster, application)
	storeApplication(t, cluster, cart())
	readings := &Readings{Dynamic: cluster}
	value, failure := readings.value(context.Background(), namedMemberSession, readerFor(cluster), extension.PageItem{ID: ItemDetailHealth})
	if failure != nil {
		t.Fatalf("detail health: %s", failure.Message)
	}
	rows := value.(map[string]any)["applications"].([]detailHealth)
	if len(rows) != 1 || rows[0].Name != "shop" || rows[0].Owner != "lin" || !rows[0].Paused ||
		rows[0].Replicas == nil || *rows[0].Replicas != 1 || rows[0].Health != string(v1beta1.HealthStateDegraded) ||
		len(rows[0].Conditions) != 1 || rows[0].Conditions[0]["reason"] != "RenderFailed" {
		t.Fatalf("rows = %+v, want shop's own health", rows)
	}
}

// TestDetailVolumesItem__KeepsUnresolvedDeclarationsAndResolvedFacts pins
// KOSD-C-40: a declared volume the cluster cannot resolve stays as an
// unresolved row, and a resolved one carries its own facts.
func TestDetailVolumesItem__KeepsUnresolvedDeclarationsAndResolvedFacts(t *testing.T) {
	cluster := newCluster(t)
	application := shop()
	application.Spec.Volumes = []string{"missing", "data"}
	storeApplication(t, cluster, application)
	storeVolume(t, cluster, v1beta1.Volume{
		ObjectMeta: metav1.ObjectMeta{Namespace: "home", Name: "data"},
		Spec:       v1beta1.VolumeSpec{Mobility: v1beta1.VolumeMobilityNodeLocal, Capacity: "10Gi", StorageClass: "local"},
		Status: v1beta1.VolumeStatus{
			ObjectStatus: v1beta1.ObjectStatus{Phase: "Bound", Health: v1beta1.Health{State: v1beta1.HealthStateHealthy}},
			Node:         "node-b", BoundClaim: "data-claim", Provider: v1beta1.VolumeBackend{Name: "provisioner"},
		},
	})
	readings := &Readings{Dynamic: cluster}
	value, failure := readings.value(context.Background(), owningMemberSession, readerFor(cluster), extension.PageItem{ID: ItemDetailVolumes})
	if failure != nil {
		t.Fatalf("detail volumes: %s", failure.Message)
	}
	rows := value.(map[string]any)["applications"].([]detailVolumes)
	if len(rows) != 1 {
		t.Fatalf("rows = %+v, want one", rows)
	}
	volumes := rows[0].Volumes
	if len(volumes) != 2 || volumes[0].Name != "data" || !volumes[0].Resolved ||
		volumes[0].Phase != "Bound" || volumes[0].Mobility != string(v1beta1.VolumeMobilityNodeLocal) ||
		volumes[0].Capacity != "10Gi" || volumes[0].StorageClass != "local" ||
		volumes[0].Node != "node-b" || volumes[0].BoundClaim != "data-claim" ||
		volumes[0].Provider != "provisioner" {
		t.Fatalf("volumes = %+v, want the resolved volume's facts", volumes)
	}
	if volumes[1].Name != "missing" || volumes[1].Resolved {
		t.Fatalf("volumes = %+v, want the unresolved declaration kept", volumes)
	}
}

// TestDetailIngressItem__ListsOnlyEndpointsThatTargetTheApplication pins
// KOSD-C-43 and KOSD-C-45: the row carries its own endpoints ordered by name,
// and another application's endpoint never appears.
func TestDetailIngressItem__ListsOnlyEndpointsThatTargetTheApplication(t *testing.T) {
	cluster := newCluster(t)
	storeApplication(t, cluster, shop())
	storeEndpoint(t, cluster, v1beta1.Endpoint{
		ObjectMeta: metav1.ObjectMeta{Namespace: "home", Name: "shop-b"},
		Spec:       v1beta1.EndpointSpec{Kind: v1beta1.EndpointKindHTTPPath, TargetApp: "shop", Host: "shop.test", Path: "/b", Port: 443},
	})
	storeEndpoint(t, cluster, v1beta1.Endpoint{
		ObjectMeta: metav1.ObjectMeta{Namespace: "home", Name: "shop-a"},
		Spec:       v1beta1.EndpointSpec{Kind: v1beta1.EndpointKindHTTPHost, TargetApp: "shop", Host: "shop.test"},
		Status: v1beta1.EndpointStatus{
			ObjectStatus: v1beta1.ObjectStatus{Phase: "Ready", Health: v1beta1.Health{State: v1beta1.HealthStateHealthy}},
			Certificate:  &v1beta1.EndpointCertificate{Issuer: "kos-ca", Ready: true},
		},
	})
	storeEndpoint(t, cluster, v1beta1.Endpoint{
		ObjectMeta: metav1.ObjectMeta{Namespace: "home", Name: "cart-web"},
		Spec:       v1beta1.EndpointSpec{Kind: v1beta1.EndpointKindHTTPHost, TargetApp: "cart", Host: "cart.test"},
	})
	readings := &Readings{Dynamic: cluster}
	value, failure := readings.value(context.Background(), owningMemberSession, readerFor(cluster), extension.PageItem{ID: ItemDetailIngress})
	if failure != nil {
		t.Fatalf("detail ingress: %s", failure.Message)
	}
	rows := value.(map[string]any)["applications"].([]detailIngresses)
	if len(rows) != 1 || len(rows[0].Endpoints) != 2 {
		t.Fatalf("rows = %+v, want shop's two endpoints", rows)
	}
	if rows[0].Endpoints[0].Name != "shop-a" || rows[0].Endpoints[0].Host != "shop.test" ||
		rows[0].Endpoints[0].Certificate == nil || rows[0].Endpoints[0].Certificate.Issuer != "kos-ca" ||
		rows[0].Endpoints[1].Name != "shop-b" || rows[0].Endpoints[1].Path != "/b" ||
		rows[0].Endpoints[1].Port != 443 {
		t.Fatalf("endpoints = %+v, want name order and each endpoint's facts", rows[0].Endpoints)
	}
}

// TestDetailBackupItem__SelectsCoveringPoliciesAndReportsInvalidSelectors pins
// KOSD-C-41: a covered policy carries its schedule, retention and drill facts,
// an unparsable selector is reported, and a policy that does not cover the
// application stays out.
func TestDetailBackupItem__SelectsCoveringPoliciesAndReportsInvalidSelectors(t *testing.T) {
	cluster := newCluster(t)
	application := shop()
	application.Labels = map[string]string{"app": "shop"}
	storeApplication(t, cluster, application)
	storeBackupPolicy(t, cluster, v1beta1.BackupPolicy{
		ObjectMeta: metav1.ObjectMeta{Namespace: "home", Name: "nightly"},
		Spec: v1beta1.BackupPolicySpec{
			Selector: "app=shop", Schedule: "0 2 * * *",
			Consistency: v1beta1.BackupConsistencyQuiesced, Retention: v1beta1.BackupRetention{Keep: 5},
			Drill: v1beta1.BackupDrill{Enabled: true},
		},
		Status: v1beta1.BackupPolicyStatus{ObjectStatus: v1beta1.ObjectStatus{Phase: "Ready", Health: v1beta1.Health{State: v1beta1.HealthStateHealthy}}},
	})
	storeBackupPolicy(t, cluster, v1beta1.BackupPolicy{
		ObjectMeta: metav1.ObjectMeta{Namespace: "home", Name: "broken"},
		Spec:       v1beta1.BackupPolicySpec{Selector: "app in ("},
	})
	storeBackupPolicy(t, cluster, v1beta1.BackupPolicy{
		ObjectMeta: metav1.ObjectMeta{Namespace: "home", Name: "other"},
		Spec:       v1beta1.BackupPolicySpec{Selector: "app=cart"},
	})
	readings := &Readings{Dynamic: cluster}
	value, failure := readings.value(context.Background(), owningMemberSession, readerFor(cluster), extension.PageItem{ID: ItemDetailBackup})
	if failure != nil {
		t.Fatalf("detail backup: %s", failure.Message)
	}
	rows := value.(map[string]any)["applications"].([]detailBackups)
	if len(rows) != 1 || len(rows[0].Policies) != 2 {
		t.Fatalf("rows = %+v, want the covering and invalid policies", rows)
	}
	nightly := rows[0].Policies[1]
	if nightly.Name != "nightly" || nightly.Schedule != "0 2 * * *" ||
		nightly.Consistency != string(v1beta1.BackupConsistencyQuiesced) || nightly.Retention != 5 ||
		!nightly.Drill || nightly.Phase != "Ready" || nightly.Health != string(v1beta1.HealthStateHealthy) {
		t.Fatalf("policy = %+v, want the covering policy's facts", nightly)
	}
	if broken := rows[0].Policies[0]; broken.Name != "broken" || !strings.Contains(broken.Invalid, "选择器无法解析") {
		t.Fatalf("policy = %+v, want the invalid selector reported", broken)
	}
}

// TestDetailDriftItem__RendersThePolicyAndTheRecordedEntries pins KOSD-C-35.
func TestDetailDriftItem__RendersThePolicyAndTheRecordedEntries(t *testing.T) {
	cluster := newCluster(t)
	application := shop()
	application.Spec.DriftPolicy = v1beta1.DriftPolicyAdopt
	application.Status.Drift = []v1beta1.DriftEntry{{
		Object: v1beta1.ObjectRef{Kind: "Volume", Namespace: "home", Name: "data"},
		Path:   "spec.capacity", External: "20Gi", Expected: "10Gi",
	}}
	storeApplication(t, cluster, application)
	readings := &Readings{Dynamic: cluster}
	value, failure := readings.value(context.Background(), owningMemberSession, readerFor(cluster), extension.PageItem{ID: ItemDetailDrift})
	if failure != nil {
		t.Fatalf("detail drift: %s", failure.Message)
	}
	rows := value.(map[string]any)["applications"].([]detailDrift)
	if len(rows) != 1 || rows[0].Policy != string(v1beta1.DriftPolicyAdopt) || len(rows[0].Entries) != 1 ||
		rows[0].Entries[0].Path != "spec.capacity" {
		t.Fatalf("rows = %+v, want the declared policy and the recorded entry", rows)
	}
}

// TestDetailEventsItem__GroupsTheWindowEventsNewestFirstAndBoundsEachRow pins
// KOSD-C-64 and KOSD-AC-59: only events about the application appear, newest
// first, and one row carries at most the declared bound.
func TestDetailEventsItem__GroupsTheWindowEventsNewestFirstAndBoundsEachRow(t *testing.T) {
	cluster := newCluster(t)
	storeApplication(t, cluster, shop())
	storeEvent(t, cluster, "older", "home", api.Group+"/v1beta1", "Application", "shop", readAt.Add(-2*time.Hour))
	for index := range detailEventLimit + 2 {
		storeEvent(t, cluster, eventName(index), "home", api.Group+"/v1beta1", "Application", "shop",
			readAt.Add(-time.Duration(index+1)*time.Minute))
	}
	storeEvent(t, cluster, "other-app", "home", api.Group+"/v1beta1", "Application", "cart", readAt.Add(-time.Minute))
	readings := &Readings{Dynamic: cluster, Now: func() time.Time { return readAt }}
	value, failure := readings.value(context.Background(), ownerSession, readerFor(cluster), extension.PageItem{ID: ItemDetailEvents})
	if failure != nil {
		t.Fatalf("detail events: %s", failure.Message)
	}
	got := value.(map[string]any)
	rows := got["applications"].([]detailEvents)
	if len(rows) != 1 {
		t.Fatalf("rows = %+v, want shop's row", rows)
	}
	events := rows[0].Events
	if len(events) != detailEventLimit {
		t.Fatalf("events = %d, want the %d bound", len(events), detailEventLimit)
	}
	if events[0].Name != eventName(0) || events[1].Name != eventName(1) ||
		events[len(events)-1].Name != eventName(detailEventLimit-1) {
		t.Fatalf("events = %+v, want the newest first", events)
	}
}

// eventName is the name of the index-th event a detail-events case seeds.
func eventName(index int) string {
	return "event-" + string(rune('a'+index))
}

// TestDetailItems__FailWhenTheirSourceCannotBeRead pins C-64: an unreadable
// source is a cluster-unavailable read failure, never an empty result.
func TestDetailItems__FailWhenTheirSourceCannotBeRead(t *testing.T) {
	cases := []struct {
		item     string
		resource string
	}{
		{item: ItemInstalled, resource: "applications"},
		{item: ItemInstallable, resource: "applicationdefinitions"},
		{item: ItemDetailVolumes, resource: "volumes"},
		{item: ItemDetailIngress, resource: "endpoints"},
		{item: ItemDetailBackup, resource: "backuppolicies"},
		{item: ItemDetailEvents, resource: "events"},
	}
	for _, testCase := range cases {
		t.Run(testCase.item, func(t *testing.T) {
			cluster := newCluster(t)
			failRead(t, cluster, testCase.resource)
			failure := readFailureOf(t, &Readings{Dynamic: cluster}, ownerSession, testCase.item)
			if failure.Code != controlplane.CodeClusterUnavailable || failure.Stage != controlplane.StageRead {
				t.Fatalf("failure = %+v, want a cluster-unavailable read failure", failure)
			}
		})
	}
}

// TestPodProjectionItem__ListsVisibleApplicationsWithTheirProjectionAndStopReason
// pins KOSD-C-76 and KOSD-C-59: each visible application has its own projection
// address, and a stopped one states why its list is empty.
func TestPodProjectionItem__ListsVisibleApplicationsWithTheirProjectionAndStopReason(t *testing.T) {
	cluster := newCluster(t)
	storeApplication(t, cluster, shop())
	paused := cart()
	paused.Spec.Paused = true
	storeApplication(t, cluster, paused)
	readings := &Readings{Dynamic: cluster}
	value, failure := readings.value(context.Background(), owningMemberSession, readerFor(cluster), extension.PageItem{ID: ItemPods})
	if failure != nil {
		t.Fatalf("pods: %s", failure.Message)
	}
	rows := value.(map[string]any)["applications"].([]podRow)
	if len(rows) != 1 || rows[0].Name != "shop" || rows[0].Paused || rows[0].Reason != "" ||
		rows[0].Path != "/api/v1/pods/home/shop" {
		t.Fatalf("rows = %+v, want shop's projection address", rows)
	}
	value, failure = (&Readings{Dynamic: cluster}).value(context.Background(), ownerSession, readerFor(cluster), extension.PageItem{ID: ItemPods})
	if failure != nil {
		t.Fatalf("pods: %s", failure.Message)
	}
	rows = value.(map[string]any)["applications"].([]podRow)
	if len(rows) != 2 || rows[0].Name != "cart" || !rows[0].Paused || rows[0].Reason != PodsStoppedReason {
		t.Fatalf("rows = %+v, want the stopped application's empty-list reason", rows)
	}
}

// TestPodLogsItem__NamesThePerApplicationRead pins KOSD-C-64: the log row
// carries one address and no lines.
func TestPodLogsItem__NamesThePerApplicationRead(t *testing.T) {
	cluster := newCluster(t)
	storeApplication(t, cluster, shop())
	readings := &Readings{Dynamic: cluster}
	value, failure := readings.value(context.Background(), owningMemberSession, readerFor(cluster), extension.PageItem{ID: ItemPodLogs})
	if failure != nil {
		t.Fatalf("pod logs: %s", failure.Message)
	}
	got := value.(map[string]any)
	if got["rule"] != PodLogRule {
		t.Fatalf("rule = %v, want the pod log rule", got["rule"])
	}
	rows := got["applications"].([]podLogsRow)
	if len(rows) != 1 || rows[0].Path != "/api/v1/logs/home/shop" {
		t.Fatalf("rows = %+v, want shop's log address", rows)
	}
}

// TestPodDeleteItem__OffersOnlyAnOwnedAndDeletableApplication pins KOSD-C-77
// and KOSD-C-59: the Owner and the owning Member receive the target; a named
// member, a Guest and a stopped application's row are left out.
func TestPodDeleteItem__OffersOnlyAnOwnedAndDeletableApplication(t *testing.T) {
	cluster := newCluster(t)
	storeApplication(t, cluster, shop())
	paused := cart()
	paused.Spec.Paused = true
	storeApplication(t, cluster, paused)
	cases := []struct {
		name    string
		session identity.Session
		want    []string
	}{
		{name: "the Owner receives the deletable application", session: ownerSession, want: []string{"shop"}},
		{name: "the owning Member receives its own", session: owningMemberSession, want: []string{"shop"}},
		{name: "a named non-owning Member receives none", session: namedMemberSession},
		{name: "a Guest receives none", session: guestSession},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			value, failure := (&Readings{Dynamic: cluster}).value(
				context.Background(), testCase.session, readerFor(cluster), extension.PageItem{ID: ItemPodDelete})
			if failure != nil {
				t.Fatalf("pod delete: %s", failure.Message)
			}
			rows := value.(map[string]any)["applications"].([]podDeleteTarget)
			names := make([]string, 0, len(rows))
			for _, row := range rows {
				names = append(names, row.Name)
			}
			if strings.Join(names, ",") != strings.Join(testCase.want, ",") {
				t.Fatalf("targets = %v, want %v", names, testCase.want)
			}
		})
	}
}

// TestMaintenanceNodes__ListsOnlyCordonedNodes pins KOSD-C-65: a schedulable
// node never appears in the maintenance group.
func TestMaintenanceNodes__ListsOnlyCordonedNodes(t *testing.T) {
	cluster := newCluster(t)
	storeNode(t, cluster, "scheduled", true, false)
	storeNode(t, cluster, "cordoned", true, true)
	value, failure := maintenanceNodes(context.Background(), readerFor(cluster))
	if failure != nil {
		t.Fatalf("maintenance-nodes: %s", failure.Message)
	}
	nodes := value.(map[string]any)["nodes"].([]nodeReadiness)
	if len(nodes) != 1 || nodes[0].Name != "cordoned" || !nodes[0].Ready {
		t.Fatalf("nodes = %+v, want the cordoned node alone", nodes)
	}
}

// TestMaintenanceAffected__ListsNodeLocalApplicationsPerCordonedNode pins
// KOSD-C-65 and KOSD-C-38: only an application whose node-local volume binds a
// cordoned node is affected, and an invisible application stays out.
func TestMaintenanceAffected__ListsNodeLocalApplicationsPerCordonedNode(t *testing.T) {
	cluster := newCluster(t)
	storeNode(t, cluster, "node-a", true, false)
	storeNode(t, cluster, "node-b", true, true)
	bound := shop()
	bound.Spec.Volumes = []string{"data"}
	storeApplication(t, cluster, bound)
	movable := applicationAt("home", "movable", "lin", nil, false)
	movable.Spec.Volumes = []string{"shared"}
	storeApplication(t, cluster, movable)
	invisible := cart()
	invisible.Spec.Volumes = []string{"data"}
	storeApplication(t, cluster, invisible)
	storeVolume(t, cluster, v1beta1.Volume{
		ObjectMeta: metav1.ObjectMeta{Namespace: "home", Name: "data"},
		Spec:       v1beta1.VolumeSpec{Mobility: v1beta1.VolumeMobilityNodeLocal},
		Status:     v1beta1.VolumeStatus{Node: "node-b"},
	})
	storeVolume(t, cluster, v1beta1.Volume{
		ObjectMeta: metav1.ObjectMeta{Namespace: "home", Name: "shared"},
		Spec:       v1beta1.VolumeSpec{Mobility: v1beta1.VolumeMobilityClusterMovable},
		Status:     v1beta1.VolumeStatus{Node: "node-b"},
	})
	value, failure := maintenanceAffected(context.Background(), readerFor(cluster), namedMemberSession)
	if failure != nil {
		t.Fatalf("maintenance-affected: %s", failure.Message)
	}
	nodes := value.(map[string]any)["nodes"].([]nodeApplications)
	if len(nodes) != 1 || nodes[0].Node != "node-b" || len(nodes[0].Applications) != 1 ||
		nodes[0].Applications[0] != "home/shop" {
		t.Fatalf("nodes = %+v, want shop alone affected through node-b", nodes)
	}
}

// TestMaintenanceAffected__AnswersAnEmptyGroupWithoutCordonedNodes pins the
// early return: no cordoned node means no affected application, even with
// volumes present.
func TestMaintenanceAffected__AnswersAnEmptyGroupWithoutCordonedNodes(t *testing.T) {
	cluster := newCluster(t)
	storeNode(t, cluster, "node-a", true, false)
	value, failure := maintenanceAffected(context.Background(), readerFor(cluster), ownerSession)
	if failure != nil {
		t.Fatalf("maintenance-affected: %s", failure.Message)
	}
	if nodes := value.(map[string]any)["nodes"].([]any); len(nodes) != 0 {
		t.Fatalf("nodes = %+v, want an empty group", nodes)
	}
}
