package app

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/tsic404/kosd/api/v1beta1"
	kosapp "github.com/tsic404/kosd/pkg/app"
	"github.com/tsic404/kosd/pkg/controlplane"
	"github.com/tsic404/kosd/pkg/identity"
	"github.com/tsic404/kosd/pkg/write"
)

// TestAbnormal__TreatsAnUnhealthyStateOrAnUnmetConditionAsAbnormal pins
// KOSD-C-53's computed rule: an object is abnormal when its health is present
// and not Healthy, or when one of its conditions is not met.
func TestAbnormal__TreatsAnUnhealthyStateOrAnUnmetConditionAsAbnormal(t *testing.T) {
	met := metav1.Condition{Type: "Reconciled", Status: metav1.ConditionTrue}
	unmet := metav1.Condition{Type: "Reconciled", Status: metav1.ConditionFalse}
	cases := []struct {
		name   string
		status v1beta1.ObjectStatus
		want   bool
	}{
		{name: "an object without a health state is not judged abnormal", status: v1beta1.ObjectStatus{}},
		{name: "healthy with every condition met is normal", status: v1beta1.ObjectStatus{
			Health: v1beta1.Health{State: v1beta1.HealthStateHealthy}, Conditions: []metav1.Condition{met}}},
		{name: "a degraded health state is abnormal", status: v1beta1.ObjectStatus{
			Health: v1beta1.Health{State: v1beta1.HealthStateDegraded}}, want: true},
		{name: "an unavailable health state is abnormal", status: v1beta1.ObjectStatus{
			Health: v1beta1.Health{State: v1beta1.HealthStateUnavailable}}, want: true},
		{name: "an unmet condition is abnormal even when healthy", status: v1beta1.ObjectStatus{
			Health: v1beta1.Health{State: v1beta1.HealthStateHealthy}, Conditions: []metav1.Condition{unmet}}, want: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := abnormal(testCase.status); got != testCase.want {
				t.Fatalf("abnormal(%+v) = %v, want %v", testCase.status, got, testCase.want)
			}
		})
	}
}

// TestConditionsOf__RendersTheFieldsThePageShows pins that every condition
// keeps its type, status, reason and message.
func TestConditionsOf__RendersTheFieldsThePageShows(t *testing.T) {
	views := conditionsOf([]metav1.Condition{{
		Type: "Reconciled", Status: metav1.ConditionFalse, Reason: "RenderFailed", Message: "下游渲染失败",
	}})
	if len(views) != 1 {
		t.Fatalf("conditions = %v, want one row", views)
	}
	row := views[0]
	if row["type"] != "Reconciled" || row["status"] != "False" ||
		row["reason"] != "RenderFailed" || row["message"] != "下游渲染失败" {
		t.Fatalf("condition row = %v, want every field carried", row)
	}
	if empty := conditionsOf(nil); len(empty) != 0 {
		t.Fatalf("conditions of no conditions = %v, want empty", empty)
	}
}

// TestBehindDefinition__ComparesTheAppliedBaselineWithTheDefinitionDigest pins
// the definition-changed branch: only a known applied baseline and a non-empty
// definition digest can differ.
func TestBehindDefinition__ComparesTheAppliedBaselineWithTheDefinitionDigest(t *testing.T) {
	cases := []struct {
		name       string
		applied    *v1beta1.AppliedState
		definition string
		want       bool
	}{
		{name: "a definition without a digest never differs", definition: ""},
		{name: "an application without an applied baseline never differs", definition: "sha256:v2"},
		{name: "an applied baseline without a digest never differs", applied: &v1beta1.AppliedState{}, definition: "sha256:v2"},
		{name: "the same digest does not differ", applied: &v1beta1.AppliedState{DefinitionDigest: "sha256:v1"}, definition: "sha256:v1"},
		{name: "a different digest differs", applied: &v1beta1.AppliedState{DefinitionDigest: "sha256:v1"}, definition: "sha256:v2", want: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			application := v1beta1.Application{Status: v1beta1.ApplicationStatus{Applied: testCase.applied}}
			definition := v1beta1.ApplicationDefinition{Spec: v1beta1.ApplicationDefinitionSpec{
				Package: v1beta1.PackageIdentity{Digest: testCase.definition},
			}}
			if got := behindDefinition(application, definition); got != testCase.want {
				t.Fatalf("behindDefinition = %v, want %v", got, testCase.want)
			}
		})
	}
}

// TestBehind__ReportsOnlyATargetTheAppliedBaselineHasNotReached pins the
// requested branch: a settled target is not pending, and an absent baseline is.
func TestBehind__ReportsOnlyATargetTheAppliedBaselineHasNotReached(t *testing.T) {
	cases := []struct {
		name    string
		applied *v1beta1.AppliedState
		want    bool
	}{
		{name: "an application without a baseline is behind", want: true},
		{name: "a baseline without a digest is behind", applied: &v1beta1.AppliedState{}, want: true},
		{name: "a baseline that reached the target is settled", applied: &v1beta1.AppliedState{DefinitionDigest: "sha256:v2"}},
		{name: "a baseline short of the target is behind", applied: &v1beta1.AppliedState{DefinitionDigest: "sha256:v1"}, want: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			application := v1beta1.Application{Status: v1beta1.ApplicationStatus{
				Applied: testCase.applied,
				Upgrade: &v1beta1.UpgradeStatus{Target: "sha256:v2"},
			}}
			if got := behind(application); got != testCase.want {
				t.Fatalf("behind = %v, want %v", got, testCase.want)
			}
		})
	}
}

// TestMayWriteApplication__FollowsTheRoleAndOwnershipRule pins KOSD-C-59: the
// Owner writes every application, a Member only the ones it owns, a Guest none,
// and an ownerless application belongs to the Owner alone.
func TestMayWriteApplication__FollowsTheRoleAndOwnershipRule(t *testing.T) {
	cases := []struct {
		name    string
		session identity.Session
		owner   string
		want    bool
	}{
		{name: "the global Owner writes an application it does not own", session: ownerSession, owner: "lin", want: true},
		{name: "a Member writes the application it owns", session: owningMemberSession, owner: "lin", want: true},
		{name: "a Member does not write another account's application", session: strangerMemberSession, owner: "lin"},
		{name: "a Guest writes none", session: guestSession, owner: "guest"},
		{name: "an ownerless application belongs to the Owner alone", session: owningMemberSession},
		{name: "the Owner writes an ownerless application", session: ownerSession, want: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			application := v1beta1.Application{Spec: v1beta1.ApplicationSpec{Owner: testCase.owner}}
			if got := mayWriteApplication(testCase.session, application); got != testCase.want {
				t.Fatalf("mayWriteApplication = %v, want %v", got, testCase.want)
			}
		})
	}
}

// TestActionable__OffersEachActionOnlyInTheStatesTheControlPlaneAccepts pins
// KOSD-C-66's state rule per entry: the three lifecycle entries follow the
// paused marker and the phase, reinstall needs a Ready or Failed application,
// and every entry refuses an uninstalling or deleting one.
func TestActionable__OffersEachActionOnlyInTheStatesTheControlPlaneAccepts(t *testing.T) {
	running := v1beta1.Application{Status: v1beta1.ApplicationStatus{ObjectStatus: v1beta1.ObjectStatus{Phase: kosapp.PhaseReady}}}
	paused := running
	paused.Spec.Paused = true
	failed := v1beta1.Application{Status: v1beta1.ApplicationStatus{ObjectStatus: v1beta1.ObjectStatus{Phase: kosapp.PhaseFailed}}}
	upgrading := v1beta1.Application{Status: v1beta1.ApplicationStatus{ObjectStatus: v1beta1.ObjectStatus{Phase: kosapp.PhaseUpgrading}}}
	uninstalling := v1beta1.Application{Status: v1beta1.ApplicationStatus{ObjectStatus: v1beta1.ObjectStatus{Phase: kosapp.PhaseUninstalling}}}
	deleting := running
	now := metav1.NewTime(readAt)
	deleting.DeletionTimestamp = &now

	cases := []struct {
		name        string
		item        string
		application v1beta1.Application
		want        bool
	}{
		{name: "stop applies to a running application", item: ItemStop, application: running, want: true},
		{name: "stop does not apply to a paused application", item: ItemStop, application: paused},
		{name: "start applies to a paused application", item: ItemStart, application: paused, want: true},
		{name: "start does not apply to a running application", item: ItemStart, application: running},
		{name: "restart applies to a Ready application", item: ItemRestart, application: running, want: true},
		{name: "restart applies to an Upgrading application", item: ItemRestart, application: upgrading, want: true},
		{name: "restart does not apply to a Failed application", item: ItemRestart, application: failed},
		{name: "reinstall applies to a Ready application", item: ItemReinstall, application: running, want: true},
		{name: "reinstall applies to a Failed application", item: ItemReinstall, application: failed, want: true},
		{name: "reinstall does not apply to an Upgrading application", item: ItemReinstall, application: upgrading},
		{name: "scale applies to a paused application", item: ItemScale, application: paused, want: true},
		{name: "resource spec applies to an upgrading application", item: ItemResourceSpec, application: upgrading, want: true},
		{name: "uninstall applies to a Ready application", item: ItemUninstall, application: running, want: true},
		{name: "uninstall does not apply to an uninstalling application", item: ItemUninstall, application: uninstalling},
		{name: "stop does not apply to a deleting application", item: ItemStop, application: deleting},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := actionable(testCase.item, testCase.application); got != testCase.want {
				t.Fatalf("actionable(%q) = %v, want %v", testCase.item, got, testCase.want)
			}
		})
	}
}

// TestTargetOf__StartsFromTheSpecAndTheReconcilerProjection pins KOSD-C-67's
// form values: the spec supplies replicas and resources, an unconstrained
// application is marked unlimited, and the projection supplies the LimitRange
// that still applies.
func TestTargetOf__StartsFromTheSpecAndTheReconcilerProjection(t *testing.T) {
	replicas := int32(3)
	resources := &v1beta1.ResourceRequirements{Limits: v1beta1.ResourceList{CPU: "1"}}
	unconstrained := v1beta1.Application{
		ObjectMeta: metav1.ObjectMeta{Namespace: "home", Name: "shop", ResourceVersion: "7"},
		Spec:       v1beta1.ApplicationSpec{Replicas: &replicas, Paused: true},
		Status: v1beta1.ApplicationStatus{ObjectStatus: v1beta1.ObjectStatus{Phase: kosapp.PhaseReady},
			Resources: &v1beta1.ResourceStatus{Unlimited: true, LimitRange: "kos-defaults"}},
	}
	target := targetOf(unconstrained)
	if target.Namespace != "home" || target.Name != "shop" || target.Phase != kosapp.PhaseReady ||
		!target.Paused || target.Replicas == nil || *target.Replicas != 3 ||
		!target.Unlimited || target.LimitRange != "kos-defaults" || target.ResourceVersion != "7" {
		t.Fatalf("target = %+v, want the spec and projection values", target)
	}

	constrained := unconstrained
	constrained.Spec.Resources = resources
	constrained.Status.Resources = &v1beta1.ResourceStatus{LimitRange: "team-defaults"}
	target = targetOf(constrained)
	if target.Unlimited || target.LimitRange != "team-defaults" || target.Resources == nil ||
		target.Resources.Limits.CPU != "1" {
		t.Fatalf("target = %+v, want the declared resources and the projection LimitRange", target)
	}

	withoutProjection := v1beta1.Application{}
	if target := targetOf(withoutProjection); !target.Unlimited {
		t.Fatalf("target = %+v, want an application without declared resources marked unlimited", target)
	}
}

// TestCovers__BindsAPolicyBySelectorAndReportsAnUnparsableOne pins KOSD-C-41:
// the selector decides the range, and a selector the rule cannot parse is a
// reported reason rather than a silent non-match.
func TestCovers__BindsAPolicyBySelectorAndReportsAnUnparsableOne(t *testing.T) {
	application := v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "shop"}}}
	covering := v1beta1.BackupPolicy{Spec: v1beta1.BackupPolicySpec{Selector: "app=shop"}}
	if covered, invalid := covers(covering, application); !covered || invalid != "" {
		t.Fatalf("covers = %v, %q, want a covered application", covered, invalid)
	}
	other := v1beta1.BackupPolicy{Spec: v1beta1.BackupPolicySpec{Selector: "app=cart"}}
	if covered, invalid := covers(other, application); covered || invalid != "" {
		t.Fatalf("covers = %v, %q, want no match", covered, invalid)
	}
	broken := v1beta1.BackupPolicy{Spec: v1beta1.BackupPolicySpec{Selector: "app in ("}}
	covered, invalid := covers(broken, application)
	if covered || invalid == "" {
		t.Fatalf("covers = %v, %q, want the parse reason reported", covered, invalid)
	}
}

// TestPodDeletable__RefusesStoppedUninstallingAndDeletingApplications pins
// KOSD-C-76 and KOSD-C-33: an application with no Pods or one on its way out is
// no place to delete a replica.
func TestPodDeletable__RefusesStoppedUninstallingAndDeletingApplications(t *testing.T) {
	running := v1beta1.Application{Status: v1beta1.ApplicationStatus{ObjectStatus: v1beta1.ObjectStatus{Phase: kosapp.PhaseReady}}}
	if !podDeletable(running) {
		t.Fatal("a running application must carry the delete")
	}
	stopped := running
	stopped.Spec.Paused = true
	if podDeletable(stopped) {
		t.Fatal("a stopped application projects no Pod to delete")
	}
	uninstalling := running
	uninstalling.Status.Phase = kosapp.PhaseUninstalling
	if podDeletable(uninstalling) {
		t.Fatal("an uninstalling application is no place to delete a replica")
	}
	deleting := running
	now := metav1.NewTime(readAt)
	deleting.DeletionTimestamp = &now
	if podDeletable(deleting) {
		t.Fatal("a deleting application is no place to delete a replica")
	}
}

// TestApplicationPaths__ResolveTheDeclaredTemplates pins KOSD-C-64 and
// KOSD-C-76: the row addresses and the declaration share one template.
func TestApplicationPaths__ResolveTheDeclaredTemplates(t *testing.T) {
	if got, want := applicationPodsPath("home", "shop"), "/api/v1/pods/home/shop"; got != want {
		t.Fatalf("applicationPodsPath = %q, want %q", got, want)
	}
	if got, want := applicationLogPath("home", "shop"), "/api/v1/logs/home/shop"; got != want {
		t.Fatalf("applicationLogPath = %q, want %q", got, want)
	}
}

// TestOriginOf__JudgesTheNewestEffectiveCordonRecord pins KOSD-C-82: only the
// node's own cordon pair that took effect decides, a trail with no record is
// unplanned, and a trail that cannot be read is unknown.
func TestOriginOf__JudgesTheNewestEffectiveCordonRecord(t *testing.T) {
	cordoned := corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: "node-a"},
		Spec:       corev1.NodeSpec{Unschedulable: true},
	}
	scheduled := corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-b"}}
	cases := []struct {
		name  string
		node  corev1.Node
		audit AuditReader
		want  string
	}{
		{name: "a schedulable node has no origin", node: scheduled, audit: &stubAudit{}, want: MaintenanceNone},
		{name: "no audit trail is unknown", node: cordoned, want: MaintenanceUnknown},
		{
			name: "an unreadable trail is unknown", node: cordoned,
			audit: &stubAudit{err: context.DeadlineExceeded}, want: MaintenanceUnknown,
		},
		{name: "a node with no cordon record is unplanned", node: cordoned, audit: &stubAudit{}, want: MaintenanceUnplanned},
		{
			name: "the newest maintain record is planned", node: cordoned,
			audit: &stubAudit{entries: []identity.AuditEntry{{Verb: controlplane.VerbMaintain}}}, want: MaintenancePlanned,
		},
		{
			name: "the newest restore record is unplanned", node: cordoned,
			audit: &stubAudit{entries: []identity.AuditEntry{{Verb: controlplane.VerbRestore}}}, want: MaintenanceUnplanned,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			readings := &Readings{Audit: testCase.audit}
			if got := readings.originOf(context.Background(), testCase.node); got != testCase.want {
				t.Fatalf("originOf(%s) = %q, want %q", testCase.node.Name, got, testCase.want)
			}
		})
	}

	audit := &stubAudit{entries: []identity.AuditEntry{{Verb: controlplane.VerbMaintain}}}
	if got := (&Readings{Audit: audit}).originOf(context.Background(), cordoned); got != MaintenancePlanned {
		t.Fatalf("origin = %q, want planned", got)
	}
	if len(audit.objects) != 1 || audit.objects[0] != "kos.tsic.top/Node/node-a" {
		t.Fatalf("audit asked for %v, want the node's own object", audit.objects)
	}
	if len(audit.verbs) != 2 || audit.verbs[0] != controlplane.VerbMaintain ||
		audit.verbs[1] != controlplane.VerbRestore {
		t.Fatalf("audit verbs = %v, want the cordon pair", audit.verbs)
	}
	if len(audit.results) != 1 || audit.results[0] != controlplane.ResultAccepted {
		t.Fatalf("audit results = %v, want only the effective outcome", audit.results)
	}
	if len(audit.limits) != 1 || audit.limits[0] != 1 {
		t.Fatalf("audit limits = %v, want the newest record only", audit.limits)
	}
}

// TestClock__UsesTheReadMomentTheReaderWasGiven pins KOSD-C-13: a reader with
// a clock reports that moment, and one without a clock still reports a moment.
func TestClock__UsesTheReadMomentTheReaderWasGiven(t *testing.T) {
	fixed := &Readings{Now: func() time.Time { return readAt }}
	if got := fixed.clock(); !got.Equal(readAt) {
		t.Fatalf("clock = %s, want %s", got, readAt)
	}
	before := time.Now()
	got := (&Readings{}).clock()
	if got.Before(before) || got.After(time.Now()) {
		t.Fatalf("clock = %s, want a moment between %s and now", got, before)
	}
}

// TestMayWriteApplication__TreatsAnAnonymousSessionAsAReader keeps the writer
// predicate from widening a session the identity middleware could not resolve.
func TestMayWriteApplication__TreatsAnAnonymousSessionAsAReader(t *testing.T) {
	application := v1beta1.Application{Spec: v1beta1.ApplicationSpec{Owner: "lin"}}
	if mayWriteApplication(identity.Session{}, application) {
		t.Fatal("a session without a role must not write")
	}
	if mayWriteApplication(identity.Session{Username: "lin", Role: write.Role("Stranger")}, application) {
		t.Fatal("an unknown role must not write")
	}
}
