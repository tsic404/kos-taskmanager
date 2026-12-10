package app

import (
	"context"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/api/v1beta1"
	kosapp "github.com/tsic404/kosd/pkg/app"
	"github.com/tsic404/kosd/pkg/controlplane"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/identity"
	"github.com/tsic404/kosd/pkg/pages/cluster"
	"github.com/tsic404/kosd/pkg/write"
)

// application builds one Application for the projection tests, applying any
// mutation the caller asks for.
func application(namespace, name string, mutate func(*v1beta1.Application)) v1beta1.Application {
	var a v1beta1.Application
	a.Namespace = namespace
	a.Name = name
	if mutate != nil {
		mutate(&a)
	}
	return a
}

// These are unit tests for app's pure projection rules: the role, state and
// health decisions and the path and reference builders. They use no cluster, no
// shell and no product process, so the coverage they produce is unit coverage.

// TestMayWriteApplication__appliesRoleAndOwnershipRule covers KOSD-C-59/60: the
// global Owner writes every application, a Member only the ones it owns, a Guest
// none, and an application without an owner belongs to the Owner alone.
func TestMayWriteApplication__appliesRoleAndOwnershipRule(t *testing.T) {
	owned := application("team", "cart", func(a *v1beta1.Application) {
		a.Spec.Owner = "alice"
	})
	ownerless := application("team", "cart", nil)

	cases := []struct {
		name        string
		role        write.Role
		user        string
		application v1beta1.Application
		want        bool
	}{
		{"global owner writes an owned application", write.RoleOwner, "root", owned, true},
		{"global owner writes an ownerless application", write.RoleOwner, "root", ownerless, true},
		{"member writes the application it owns", write.RoleMember, "alice", owned, true},
		{"member cannot write another member's application", write.RoleMember, "bob", owned, false},
		{"member cannot write an ownerless application", write.RoleMember, "bob", ownerless, false},
		{"guest writes nothing", write.RoleGuest, "alice", owned, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			session := identity.Session{Username: tc.user, Role: tc.role}
			if got := mayWriteApplication(session, tc.application); got != tc.want {
				t.Fatalf("mayWriteApplication(%s,%s) = %v, want %v", tc.role, tc.user, got, tc.want)
			}
		})
	}
}

// TestActionable__followsApplicationState covers KOSD-C-33/66: an uninstalling or
// deleted application is never actionable, stop follows Paused, start follows
// paused, restart needs Ready or Upgrading, reinstall needs Ready or Failed.
func TestActionable__followsApplicationState(t *testing.T) {
	ready := application("team", "cart", func(a *v1beta1.Application) {
		a.Status.Phase = kosapp.PhaseReady
	})
	paused := application("team", "cart", func(a *v1beta1.Application) {
		a.Spec.Paused = true
	})
	uninstalling := application("team", "cart", func(a *v1beta1.Application) {
		a.Status.Phase = kosapp.PhaseUninstalling
	})
	deleting := application("team", "cart", func(a *v1beta1.Application) {
		now := metav1.Now()
		a.DeletionTimestamp = &now
	})
	failed := application("team", "cart", func(a *v1beta1.Application) {
		a.Status.Phase = kosapp.PhaseFailed
	})

	cases := []struct {
		name        string
		item        string
		application v1beta1.Application
		want        bool
	}{
		{"stop is actionable on a running application", ItemStop, ready, true},
		{"stop is refused on a stopped application", ItemStop, paused, false},
		{"start is actionable on a stopped application", ItemStart, paused, true},
		{"start is refused on a running application", ItemStart, ready, false},
		{"restart is actionable while ready", ItemRestart, ready, true},
		{"restart is refused while degraded", ItemRestart, failed, false},
		{"reinstall is actionable while failed", ItemReinstall, failed, true},
		{"reinstall is refused while degraded but not failed", ItemReinstall, ready, true},
		{"uninstall entry is refused while uninstalling", ItemUninstall, uninstalling, false},
		{"stop is refused on an application being deleted", ItemStop, deleting, false},
		{"an unknown entry is actionable on a normal application", "some-future-entry", ready, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := actionable(tc.item, tc.application); got != tc.want {
				t.Fatalf("actionable(%q) = %v, want %v", tc.item, got, tc.want)
			}
		})
	}
}

// TestTargetOf__carriesEntryStartingValues covers KOSD-AC-61/67: the target
// carries the values the entry's form starts from, marks an unconstrained spec
// unlimited, and lets the reconciler-written projection decide the final
// unlimited and LimitRange.
func TestTargetOf__carriesEntryStartingValues(t *testing.T) {
	replicas := int32(3)
	unconstrained := application("team", "cart", func(a *v1beta1.Application) {
		a.ResourceVersion = "42"
		a.Spec.Replicas = &replicas
		a.Status.Phase = kosapp.PhaseReady
	})
	got := targetOf(unconstrained)
	if !got.Unlimited {
		t.Error("a spec with no Resources must mark the target Unlimited (KOSD-C-67)")
	}
	if got.ResourceVersion != "42" {
		t.Errorf("ResourceVersion = %q, want the uninstall precondition 42", got.ResourceVersion)
	}
	if got.Replicas == nil || *got.Replicas != 3 {
		t.Errorf("Replicas = %v, want 3", got.Replicas)
	}
	if got.LimitRange != "" {
		t.Errorf("LimitRange = %q, want empty when the reconciler wrote no projection", got.LimitRange)
	}

	constrained := application("team", "cart", func(a *v1beta1.Application) {
		a.Spec.Resources = &v1beta1.ResourceRequirements{}
		a.Status.Resources = &v1beta1.ResourceStatus{Unlimited: false, LimitRange: "team-limits"}
	})
	constrainedTarget := targetOf(constrained)
	if constrainedTarget.Unlimited {
		t.Error("the reconciler projection Unlimited=false must win over the spec default")
	}
	if constrainedTarget.LimitRange != "team-limits" {
		t.Errorf("LimitRange = %q, want team-limits", constrainedTarget.LimitRange)
	}
}

// TestAbnormal__judgesHealthAndConditions covers the abnormal rule: a health
// state other than Healthy, or any unsatisfied condition, is abnormal (KOSD-C-53).
func TestAbnormal__judgesHealthAndConditions(t *testing.T) {
	healthy := v1beta1.ObjectStatus{Health: v1beta1.Health{State: v1beta1.HealthStateHealthy}}
	if abnormal(healthy) {
		t.Error("a healthy object with no conditions is not abnormal")
	}

	degraded := v1beta1.ObjectStatus{Health: v1beta1.Health{State: "Degraded"}}
	if !abnormal(degraded) {
		t.Error("a Degraded health state is abnormal")
	}

	satisfied := v1beta1.ObjectStatus{Conditions: []metav1.Condition{
		{Type: "Reconciled", Status: metav1.ConditionTrue},
	}}
	if abnormal(satisfied) {
		t.Error("only satisfied conditions are not abnormal")
	}

	unsatisfied := v1beta1.ObjectStatus{Conditions: []metav1.Condition{
		{Type: "Reconciled", Status: metav1.ConditionFalse},
	}}
	if !abnormal(unsatisfied) {
		t.Error("an unsatisfied condition is abnormal")
	}
}

// TestNodeReady__requiresReadyConditionTrue checks a node is ready only when its
// Ready condition is True, and unknown otherwise.
func TestNodeReady__requiresReadyConditionTrue(t *testing.T) {
	ready := corev1.Node{Status: corev1.NodeStatus{Conditions: []corev1.NodeCondition{
		{Type: corev1.NodeReady, Status: corev1.ConditionTrue},
	}}}
	if !nodeReady(ready) {
		t.Error("a node with Ready=True is ready")
	}

	notReady := corev1.Node{Status: corev1.NodeStatus{Conditions: []corev1.NodeCondition{
		{Type: corev1.NodeReady, Status: corev1.ConditionFalse},
	}}}
	if nodeReady(notReady) {
		t.Error("a node with Ready=False is not ready")
	}

	if nodeReady(corev1.Node{}) {
		t.Error("a node with no Ready condition is not ready")
	}
}

// TestBehind__comparesAppliedBaselineToTarget covers TASK-C-1: an application is
// behind when the applied baseline has not reached the requested target, and a
// settled upgrade is not pending.
func TestBehind__comparesAppliedBaselineToTarget(t *testing.T) {
	if !behind(application("team", "cart", nil)) {
		t.Error("an application that never applied is behind")
	}

	settled := application("team", "cart", func(a *v1beta1.Application) {
		a.Status.Applied = &v1beta1.AppliedState{DefinitionDigest: "sha256:one"}
		a.Status.Upgrade = &v1beta1.UpgradeStatus{Target: "sha256:one"}
	})
	if behind(settled) {
		t.Error("an application whose applied digest equals the target is not behind")
	}

	requested := application("team", "cart", func(a *v1beta1.Application) {
		a.Status.Applied = &v1beta1.AppliedState{DefinitionDigest: "sha256:one"}
		a.Status.Upgrade = &v1beta1.UpgradeStatus{Target: "sha256:two"}
	})
	if !behind(requested) {
		t.Error("a requested target the baseline has not reached is behind")
	}
}

// TestBehindDefinition__comparesAppliedBaselineToPackage covers the
// definition-changed state: a definition whose package digest differs from the
// applied baseline.
func TestBehindDefinition__comparesAppliedBaselineToPackage(t *testing.T) {
	applied := application("team", "cart", func(a *v1beta1.Application) {
		a.Status.Applied = &v1beta1.AppliedState{DefinitionDigest: "sha256:old"}
	})
	definition := v1beta1.ApplicationDefinition{}
	definition.Spec.Package.Digest = "sha256:new"
	if !behindDefinition(applied, definition) {
		t.Error("a definition offering a different digest is behind")
	}

	same := application("team", "cart", func(a *v1beta1.Application) {
		a.Status.Applied = &v1beta1.AppliedState{DefinitionDigest: "sha256:same"}
	})
	definition.Spec.Package.Digest = "sha256:same"
	if behindDefinition(same, definition) {
		t.Error("a definition whose digest matches the baseline is not behind")
	}

	definition.Spec.Package.Digest = ""
	if behindDefinition(applied, definition) {
		t.Error("a definition with no digest is never behind")
	}
}

// TestApplicationLogPath__substitutesNamespaceAndName covers KOSD-C-64: the log
// address is the control plane's own, with namespace and name substituted.
func TestApplicationLogPath__substitutesNamespaceAndName(t *testing.T) {
	got := applicationLogPath("team", "cart")
	want := "/api/v1/logs/team/cart"
	if got != want {
		t.Errorf("applicationLogPath = %q, want %q", got, want)
	}
}

// TestApplicationPodsPath__substitutesNamespaceAndName covers KOSD-C-76: the Pod
// projection address is the control plane's own.
func TestApplicationPodsPath__substitutesNamespaceAndName(t *testing.T) {
	got := applicationPodsPath("team", "cart")
	want := "/api/v1/pods/team/cart"
	if got != want {
		t.Errorf("applicationPodsPath = %q, want %q", got, want)
	}
}

// TestPodDeletable__refusesStoppedAndUninstallingApplication covers KOSD-C-76/33:
// a stopped application has no Pods and an application on its way out is no place
// to act on a replica.
func TestPodDeletable__refusesStoppedAndUninstallingApplication(t *testing.T) {
	running := application("team", "cart", func(a *v1beta1.Application) {
		a.Status.Phase = kosapp.PhaseReady
	})
	if !podDeletable(running) {
		t.Error("a running application can carry a Pod delete")
	}

	stopped := application("team", "cart", func(a *v1beta1.Application) {
		a.Spec.Paused = true
	})
	if podDeletable(stopped) {
		t.Error("a stopped application projects no Pods and is not deletable")
	}

	uninstalling := application("team", "cart", func(a *v1beta1.Application) {
		a.Status.Phase = kosapp.PhaseUninstalling
	})
	if podDeletable(uninstalling) {
		t.Error("an uninstalling application is not a place to delete a Pod")
	}
}

// TestReference__prefixesProductIdentifier covers KOSD-C-18: an item reference is
// namespaced by this product's identifier.
func TestReference__prefixesProductIdentifier(t *testing.T) {
	if got, want := reference("installed-applications"), "kos-taskmanager/installed-applications"; got != want {
		t.Errorf("reference = %q, want %q", got, want)
	}
}

// TestControlPlaneAction__mapsPageActionIdToControlPlaneAction covers KOSD-C-22: the
// page action id the browser submits maps to exactly one control-plane action id, and
// an id nobody declares maps to nothing. The keys are the page action ids
// (ActionStop...), not the page item ids.
func TestControlPlaneAction__mapsPageActionIdToControlPlaneAction(t *testing.T) {
	cases := []struct {
		action string
		want   string
		known  bool
	}{
		{ActionStop, kosapp.ActionStop, true},
		{ActionStart, kosapp.ActionStart, true},
		{ActionRestart, kosapp.ActionRestart, true},
		{ActionScale, kosapp.ActionScale, true},
		{ActionReinstall, kosapp.ActionReinstall, true},
		{ActionResourceSpec, "", false},
		{ActionUninstall, "", false},
		{"action-nobody-declares", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			got, known := ControlPlaneAction(tc.action)
			if known != tc.known || got != tc.want {
				t.Errorf("ControlPlaneAction(%q) = (%q,%v), want (%q,%v)", tc.action, got, known, tc.want, tc.known)
			}
		})
	}
}

// TestConditionsOf__rendersEachConditionField checks the conditions an object
// reports render with type, status, reason and message.
func TestConditionsOf__rendersEachConditionField(t *testing.T) {
	views := conditionsOf([]metav1.Condition{
		{Type: "Reconciled", Status: metav1.ConditionFalse, Reason: "RenderFailed", Message: "render refused"},
	})
	if len(views) != 1 {
		t.Fatalf("conditionsOf rendered %d views, want 1", len(views))
	}
	view := views[0]
	if view["type"] != "Reconciled" {
		t.Errorf("type = %v, want Reconciled", view["type"])
	}
	if view["status"] != string(metav1.ConditionFalse) {
		t.Errorf("status = %v, want False", view["status"])
	}
	if view["reason"] != "RenderFailed" {
		t.Errorf("reason = %v, want RenderFailed", view["reason"])
	}
	if view["message"] != "render refused" {
		t.Errorf("message = %v, want 'render refused'", view["message"])
	}
}

// TestDetailHealthOf__carriesOwnFacts covers DASH-C-52: the detail health row
// carries the application's own phase, health, conditions, owner, pause and
// replica values.
func TestDetailHealthOf__carriesOwnFacts(t *testing.T) {
	replicas := int32(2)
	a := application("team", "cart", func(a *v1beta1.Application) {
		a.Spec.Owner = "alice"
		a.Spec.Paused = true
		a.Spec.Replicas = &replicas
		a.Status.Phase = kosapp.PhaseReady
		a.Status.Health = v1beta1.Health{State: v1beta1.HealthStateHealthy}
		a.Status.Conditions = []metav1.Condition{{Type: "Reconciled", Status: metav1.ConditionTrue}}
	})
	row := detailHealthOf(a)
	if row.Namespace != "team" || row.Name != "cart" {
		t.Errorf("row = %s/%s, want team/cart", row.Namespace, row.Name)
	}
	if row.Owner != "alice" {
		t.Errorf("Owner = %q, want alice", row.Owner)
	}
	if row.Phase != kosapp.PhaseReady {
		t.Errorf("Phase = %q, want Ready", row.Phase)
	}
	if row.Health != string(v1beta1.HealthStateHealthy) {
		t.Errorf("Health = %q, want Healthy", row.Health)
	}
	if !row.Paused {
		t.Error("Paused = false, want true")
	}
	if row.Replicas == nil || *row.Replicas != 2 {
		t.Errorf("Replicas = %v, want 2", row.Replicas)
	}
	if len(row.Conditions) != 1 {
		t.Errorf("Conditions = %d, want 1", len(row.Conditions))
	}
}

// TestDetailIngressOf__carriesOwnFacts covers KOSD-C-43: one endpoint row carries
// its own kind, host, path, port, phase, health and certificate.
func TestDetailIngressOf__carriesOwnFacts(t *testing.T) {
	certificate := &v1beta1.EndpointCertificate{}
	endpoint := v1beta1.Endpoint{}
	endpoint.Name = "cart-http"
	endpoint.Namespace = "team"
	endpoint.Spec.Kind = "http.path"
	endpoint.Spec.Host = "cart.example.com"
	endpoint.Spec.Path = "/cart"
	endpoint.Spec.Port = 0
	endpoint.Status.Phase = "Ready"
	endpoint.Status.Health = v1beta1.Health{State: v1beta1.HealthStateHealthy}
	endpoint.Status.Certificate = certificate

	got := detailIngressOf(endpoint)
	if got.Name != "cart-http" || got.Kind != "http.path" || got.Host != "cart.example.com" || got.Path != "/cart" {
		t.Errorf("endpoint row = %+v, want the endpoint's own facts", got)
	}
	if got.Phase != "Ready" || got.Health != string(v1beta1.HealthStateHealthy) {
		t.Errorf("phase/health = %q/%q, want Ready/Healthy", got.Phase, got.Health)
	}
	if got.Certificate != certificate {
		t.Error("Certificate must be carried through")
	}
}

// TestDetailVolumeOf__carriesOwnFacts covers KOSD-C-40: one volume row carries the
// volume object's own state, and is marked resolved because the cluster resolved it.
func TestDetailVolumeOf__carriesOwnFacts(t *testing.T) {
	volume := v1beta1.Volume{}
	volume.Name = "cart-data"
	volume.Status.Phase = "Bound"
	volume.Status.Health = v1beta1.Health{State: v1beta1.HealthStateHealthy}
	volume.Spec.Mobility = "node"
	volume.Spec.Capacity = "10Gi"
	volume.Spec.StorageClass = "local"
	volume.Status.Node = "node-1"
	volume.Status.BoundClaim = "cart-data"
	volume.Status.Provider.Name = "local-path"

	got := detailVolumeOf(volume)
	if !got.Resolved {
		t.Error("a volume the cluster resolved must be marked Resolved")
	}
	if got.Name != "cart-data" || got.Phase != "Bound" || got.Capacity != "10Gi" ||
		got.StorageClass != "local" || got.Node != "node-1" || got.BoundClaim != "cart-data" ||
		got.Provider != "local-path" {
		t.Errorf("volume row = %+v, want the volume object's own facts", got)
	}
}

// TestObjectKey__ordersByKindNamespaceName checks the abnormal-object ordering key.
func TestObjectKey__ordersByKindNamespaceName(t *testing.T) {
	object := map[string]any{"kind": "Pod", "namespace": "team", "name": "cart-0"}
	if got, want := objectKey(object), "Pod/team/cart-0"; got != want {
		t.Errorf("objectKey = %q, want %q", got, want)
	}
}

// TestUsageReadings__reportsAvailabilityFromSource covers TASK-C-2: the usage item
// states that no metric source is configured when the source is nil.
func TestUsageReadings__reportsAvailabilityFromSource(t *testing.T) {
	readings := &Readings{}
	value, failure := readings.applicationUsage(t.Context(), identity.Session{})
	if failure != nil {
		t.Fatalf("applicationUsage returned a failure: %v", failure)
	}
	if available, _ := value.(map[string]any)["available"].(bool); available {
		t.Error("a nil Usage source must report available=false")
	}
	if reason, _ := value.(map[string]any)["reason"].(string); !strings.Contains(reason, "指标来源") {
		t.Errorf("reason = %q, want the no-metric-source statement", reason)
	}
}

// TestValue__refusesUndeclaredItem covers KOSD-C-53: an item id the reader does not
// declare resolves to a read-stage internal error, not a silent value.
func TestValue__refusesUndeclaredItem(t *testing.T) {
	readings := &Readings{}
	_, failure := readings.value(t.Context(), identity.Session{}, nil, extension.PageItem{ID: "nobody-declares"})

	if failure == nil {
		t.Fatal("value must refuse an item id with no source")
	}
	// Assert each field separately: an error with the right code but the wrong
	// stage (or the reverse) is not the read-stage internal error the
	// undeclared-item refusal promises.
	if failure.Code != controlplane.CodeInternal {
		t.Errorf("failure.Code = %q, want %q", failure.Code, controlplane.CodeInternal)
	}
	if failure.Stage != controlplane.StageRead {
		t.Errorf("failure.Stage = %q, want %q", failure.Stage, controlplane.StageRead)
	}
}

// readerWith builds a cluster.Reader over an in-memory fake dynamic client, the
// same in-process double the acceptance fixtures use. It stores unstructured
// objects the reads decode, with no cluster, HTTP server or product process, so
// the coverage it produces is unit coverage.
func readerWith(t *testing.T, objects ...map[string]any) *cluster.Reader {
	t.Helper()
	scheme := runtime.NewScheme()
	lists := map[schema.GroupVersionResource]string{}
	for _, kind := range api.Kinds() {
		resource, ok := api.ResourceName(kind)
		if !ok {
			t.Fatalf("kernel kind %s has no resource name", kind)
		}
		gvk := schema.GroupVersionKind{Group: api.Group, Version: v1beta1.GroupVersion.Version, Kind: kind}
		scheme.AddKnownTypeWithName(gvk, &unstructured.Unstructured{})
		scheme.AddKnownTypeWithName(gvk.GroupVersion().WithKind(kind+"List"), &unstructured.UnstructuredList{})
		lists[gvk.GroupVersion().WithResource(resource)] = kind + "List"
	}
	for _, native := range []struct {
		gvk      schema.GroupVersionKind
		resource string
	}{
		{schema.GroupVersionKind{Version: "v1", Kind: "Node"}, "nodes"},
		{schema.GroupVersionKind{Version: "v1", Kind: "Event"}, "events"},
		{schema.GroupVersionKind{Version: "v1", Kind: "Namespace"}, "namespaces"},
		{schema.GroupVersionKind{Version: "v1", Kind: "ConfigMap"}, "configmaps"},
		{schema.GroupVersionKind{Version: "v1", Kind: "Pod"}, "pods"},
		{schema.GroupVersionKind{Version: "v1", Kind: "LimitRange"}, "limitranges"},
		{schema.GroupVersionKind{Version: "v1", Kind: "PersistentVolumeClaim"}, "persistentvolumeclaims"},
		{schema.GroupVersionKind{Version: "v1", Kind: "PersistentVolume"}, "persistentvolumes"},
		{schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}, "deployments"},
	} {
		scheme.AddKnownTypeWithName(native.gvk, &unstructured.Unstructured{})
		scheme.AddKnownTypeWithName(native.gvk.GroupVersion().WithKind(native.gvk.Kind+"List"), &unstructured.UnstructuredList{})
		lists[native.gvk.GroupVersion().WithResource(native.resource)] = native.gvk.Kind + "List"
	}
	client := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, lists)
	for _, object := range objects {
		stored := &unstructured.Unstructured{Object: object}
		if stored.GetResourceVersion() == "" {
			stored.SetResourceVersion("1")
		}
		gvk := stored.GroupVersionKind()
		resource, ok := api.ResourceName(gvk.Kind)
		if !ok {
			resource = nativeResource(gvk.Kind)
		}
		if _, err := client.Resource(schema.GroupVersionResource{
			Group: gvk.Group, Version: gvk.Version, Resource: resource,
		}).Namespace(stored.GetNamespace()).Create(context.Background(), stored, metav1.CreateOptions{}); err != nil {
			t.Fatalf("seed %s/%s: %v", stored.GetNamespace(), stored.GetName(), err)
		}
	}
	return &cluster.Reader{Dynamic: client, Now: func() time.Time { return time.Unix(0, 0) }}
}

// nativeResource maps the native classes a read lists to their resource names.
func nativeResource(kind string) string {
	if kind == "Node" {
		return "nodes"
	}
	return strings.ToLower(kind) + "s"
}

// seededApplication is one application object as the reads decode it.
func seededApplication(namespace, name, owner, phase, health string) map[string]any {
	return map[string]any{
		"apiVersion": api.Group + "/v1beta1",
		"kind":       "Application",
		"metadata":   map[string]any{"namespace": namespace, "name": name, "resourceVersion": "1"},
		"spec":       map[string]any{"owner": owner},
		"status": map[string]any{
			"phase":  phase,
			"health": map[string]any{"state": health},
		},
	}
}

// TestInstalledApplications__listsVisibleRows covers KOSD-C-59/53: the installed
// read lists the applications the session may see, each with its own phase,
// health and owner values.
func TestInstalledApplications__listsVisibleRows(t *testing.T) {
	reader := readerWith(t,
		seededApplication("team", "cart", "alice", kosapp.PhaseReady, string(v1beta1.HealthStateHealthy)),
	)
	value, failure := installedApplications(context.Background(), reader, identity.Session{Username: "root", Role: write.RoleOwner})
	if failure != nil {
		t.Fatalf("installedApplications: %v", failure)
	}
	rows, _ := value.(map[string]any)["applications"].([]installedApplication)
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0].Namespace != "team" || rows[0].Name != "cart" || rows[0].Owner != "alice" {
		t.Errorf("row = %s/%s owner=%s, want team/cart owner=alice", rows[0].Namespace, rows[0].Name, rows[0].Owner)
	}
	if rows[0].Phase != kosapp.PhaseReady {
		t.Errorf("phase = %q, want Ready", rows[0].Phase)
	}
}

// TestMaintenanceNodes__listsOnlyUnschedulableNodes covers KOSD-C-65: the
// maintenance read lists the nodes taken out of scheduling and whether each is
// ready; a node still in scheduling appears nowhere.
func TestMaintenanceNodes__listsOnlyUnschedulableNodes(t *testing.T) {
	node := func(name string, unschedulable, ready bool) map[string]any {
		condition := string(corev1.ConditionFalse)
		if ready {
			condition = string(corev1.ConditionTrue)
		}
		return map[string]any{
			"apiVersion": "v1",
			"kind":       "Node",
			"metadata":   map[string]any{"name": name},
			"spec":       map[string]any{"unschedulable": unschedulable},
			"status":     map[string]any{"conditions": []any{map[string]any{"type": "Ready", "status": condition}}},
		}
	}
	reader := readerWith(t, node("node-a", true, true), node("node-b", true, false), node("node-c", false, true))
	value, failure := maintenanceNodes(context.Background(), reader)
	if failure != nil {
		t.Fatalf("maintenanceNodes: %v", failure)
	}
	views, _ := value.(map[string]any)["nodes"].([]nodeReadiness)
	if len(views) != 2 {
		t.Fatalf("views = %d, want only the two unschedulable nodes", len(views))
	}
	if views[0].Name != "node-a" || !views[0].Ready {
		t.Errorf("view[0] = %s ready=%v, want node-a ready=true", views[0].Name, views[0].Ready)
	}
	if views[1].Name != "node-b" || views[1].Ready {
		t.Errorf("view[1] = %s ready=%v, want node-b ready=false", views[1].Name, views[1].Ready)
	}
}

// TestOriginOf__judgesFromOwnNewestEffectiveRecord covers KOSD-C-82: a node in
// scheduling has no origin; with no audit source the origin is unknown; the newest
// effective record of the node's own writes decides planned versus unplanned.
func TestOriginOf__judgesFromOwnNewestEffectiveRecord(t *testing.T) {
	readings := &Readings{}
	inScheduling := corev1.Node{}
	inScheduling.Name = "node-a"
	if got := readings.originOf(context.Background(), inScheduling); got != MaintenanceNone {
		t.Errorf("originOf = %q, want none for a node still in scheduling", got)
	}

	unschedulable := corev1.Node{}
	unschedulable.Name = "node-b"
	unschedulable.Spec.Unschedulable = true
	if got := readings.originOf(context.Background(), unschedulable); got != MaintenanceUnknown {
		t.Errorf("originOf = %q, want unknown with no audit source", got)
	}

	maintain := &stubAudit{entries: []identity.AuditEntry{{Verb: controlplane.VerbMaintain}}}
	planned := &Readings{Audit: maintain}
	if got := planned.originOf(context.Background(), unschedulable); got != MaintenancePlanned {
		t.Errorf("originOf = %q, want planned for a newest maintain record", got)
	}

	restore := &stubAudit{entries: []identity.AuditEntry{{Verb: controlplane.VerbRestore}}}
	unplanned := &Readings{Audit: restore}
	if got := unplanned.originOf(context.Background(), unschedulable); got != MaintenanceUnplanned {
		t.Errorf("originOf = %q, want unplanned for a newest restore record", got)
	}
}

// stubAudit is an in-memory AuditReader a unit case drives.
type stubAudit struct {
	entries []identity.AuditEntry
	err     error
}

func (s *stubAudit) RecentAuditEntriesForObject(ctx context.Context, object string, verbs, results []string, limit int) ([]identity.AuditEntry, error) {
	return s.entries, s.err
}

// TestNodeLocalVolumes__mapsOnlyNodeLocalBoundVolumes covers KOSD-C-38: the map
// carries only node-local volumes whose bound node the status records.
func TestNodeLocalVolumes__mapsOnlyNodeLocalBoundVolumes(t *testing.T) {
	volume := func(name, mobility, node string) map[string]any {
		return map[string]any{
			"apiVersion": api.Group + "/v1beta1",
			"kind":       "Volume",
			"metadata":   map[string]any{"namespace": "team", "name": name},
			"spec":       map[string]any{"mobility": mobility},
			"status":     map[string]any{"node": node},
		}
	}
	reader := readerWith(t,
		volume("local-one", string(v1beta1.VolumeMobilityNodeLocal), "node-a"),
		volume("portable", string(v1beta1.VolumeMobilityClusterMovable), "node-b"),
		volume("unbound", string(v1beta1.VolumeMobilityNodeLocal), ""),
	)
	bound, failure := nodeLocalVolumes(context.Background(), reader)
	if failure != nil {
		t.Fatalf("nodeLocalVolumes: %v", failure)
	}
	if len(bound) != 1 || bound["team/local-one"] != "node-a" {
		t.Errorf("bound = %v, want only team/local-one -> node-a", bound)
	}
}
