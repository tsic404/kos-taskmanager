package app

import (
	"context"
	"errors"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/tsic404/kosd/api"
	"github.com/tsic404/kosd/api/v1beta1"
	"github.com/tsic404/kosd/pkg/controlplane"
	"github.com/tsic404/kosd/pkg/extension"
	"github.com/tsic404/kosd/pkg/identity"
	"github.com/tsic404/kosd/pkg/write"
)

// readAt is the moment every case reads at. It is well inside the event window
// the affected events are stamped against.
var readAt = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// The signed-in accounts a case reads as (KOSD-C-59).
var (
	ownerSession          = identity.Session{Username: "root", Role: write.RoleOwner}
	owningMemberSession   = identity.Session{Username: "lin", Role: write.RoleMember}
	namedMemberSession    = identity.Session{Username: "mei", Role: write.RoleMember}
	strangerMemberSession = identity.Session{Username: "kai", Role: write.RoleMember}
	guestSession          = identity.Session{Username: "guest", Role: write.RoleGuest}
)

// nodeClass and eventClass are the two native classes the pages read.
var (
	nodeClass  = schema.GroupVersionResource{Version: "v1", Resource: "nodes"}
	eventClass = schema.GroupVersionResource{Version: "v1", Resource: "events"}
)

// clusterClass is one class the fake cluster serves.
type clusterClass struct {
	gvr schema.GroupVersionResource
}

// newCluster builds a dynamic client serving every class the pages read: the
// native nodes and events plus the kernel kinds. Nothing reaches a real
// cluster.
func newCluster(t *testing.T) dynamic.Interface {
	t.Helper()
	scheme := runtime.NewScheme()
	lists := map[schema.GroupVersionResource]string{}
	classes := []clusterClass{{gvr: nodeClass}, {gvr: eventClass}}
	for _, kind := range api.Kinds() {
		resource, ok := api.ResourceName(kind)
		if !ok {
			t.Fatalf("kernel kind %q has no resource name", kind)
		}
		classes = append(classes, clusterClass{gvr: schema.GroupVersionResource{
			Group: api.Group, Version: v1beta1.GroupVersion.Version, Resource: resource,
		}})
	}
	for _, class := range classes {
		gvk := schema.GroupVersionKind{
			Group: class.gvr.Group, Version: class.gvr.Version, Kind: kindOf(class.gvr),
		}
		scheme.AddKnownTypeWithName(gvk, &unstructured.Unstructured{})
		scheme.AddKnownTypeWithName(gvk.GroupVersion().WithKind(gvk.Kind+"List"), &unstructured.UnstructuredList{})
		lists[class.gvr] = gvk.Kind + "List"
	}
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, lists)
}

// kindOf is the kind a resource class is served as.
func kindOf(gvr schema.GroupVersionResource) string {
	switch gvr.Resource {
	case "nodes":
		return "Node"
	case "events":
		return "Event"
	}
	for _, kind := range api.Kinds() {
		if resource, _ := api.ResourceName(kind); resource == gvr.Resource {
			return kind
		}
	}
	panic("class " + gvr.Resource + " has no kind")
}

// kernelClass resolves one kernel kind's class.
func kernelClass(t *testing.T, kind string) schema.GroupVersionResource {
	t.Helper()
	resource, ok := api.ResourceName(kind)
	if !ok {
		t.Fatalf("kernel kind %q has no resource name", kind)
	}
	return schema.GroupVersionResource{Group: api.Group, Version: v1beta1.GroupVersion.Version, Resource: resource}
}

// store writes one typed object into the fake cluster.
func store(t *testing.T, cluster dynamic.Interface, class schema.GroupVersionResource, apiVersion, kind string, object any) {
	t.Helper()
	fields, err := runtime.DefaultUnstructuredConverter.ToUnstructured(object)
	if err != nil {
		t.Fatalf("shape %s: %v", kind, err)
	}
	fields["apiVersion"] = apiVersion
	fields["kind"] = kind
	stored := &unstructured.Unstructured{Object: fields}
	if _, err := cluster.Resource(class).Namespace(stored.GetNamespace()).Create(
		context.Background(), stored, metav1.CreateOptions{}); err != nil {
		t.Fatalf("store %s: %v", kind, err)
	}
}

// storeNode writes one node whose Ready condition and scheduling state are the
// values a case names.
func storeNode(t *testing.T, cluster dynamic.Interface, name string, ready, unschedulable bool) {
	t.Helper()
	condition := corev1.ConditionFalse
	if ready {
		condition = corev1.ConditionTrue
	}
	store(t, cluster, nodeClass, "v1", "Node", &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec:       corev1.NodeSpec{Unschedulable: unschedulable},
		Status: corev1.NodeStatus{Conditions: []corev1.NodeCondition{
			{Type: corev1.NodeReady, Status: condition},
		}},
	})
}

// storeApplication writes one application object.
func storeApplication(t *testing.T, cluster dynamic.Interface, application v1beta1.Application) {
	t.Helper()
	store(t, cluster, kernelClass(t, "Application"),
		api.Group+"/"+v1beta1.GroupVersion.Version, "Application", &application)
}

// storeVolume writes one volume object.
func storeVolume(t *testing.T, cluster dynamic.Interface, volume v1beta1.Volume) {
	t.Helper()
	store(t, cluster, kernelClass(t, "Volume"),
		api.Group+"/"+v1beta1.GroupVersion.Version, "Volume", &volume)
}

// storeEndpoint writes one endpoint object.
func storeEndpoint(t *testing.T, cluster dynamic.Interface, endpoint v1beta1.Endpoint) {
	t.Helper()
	store(t, cluster, kernelClass(t, "Endpoint"),
		api.Group+"/"+v1beta1.GroupVersion.Version, "Endpoint", &endpoint)
}

// storeBackupPolicy writes one backup policy object.
func storeBackupPolicy(t *testing.T, cluster dynamic.Interface, policy v1beta1.BackupPolicy) {
	t.Helper()
	store(t, cluster, kernelClass(t, "BackupPolicy"),
		api.Group+"/"+v1beta1.GroupVersion.Version, "BackupPolicy", &policy)
}

// storeDefinition writes one application definition.
func storeDefinition(t *testing.T, cluster dynamic.Interface, name, digest, version string) {
	t.Helper()
	store(t, cluster, kernelClass(t, "ApplicationDefinition"),
		api.Group+"/"+v1beta1.GroupVersion.Version, "ApplicationDefinition",
		&v1beta1.ApplicationDefinition{
			ObjectMeta: metav1.ObjectMeta{Name: name},
			Spec:       v1beta1.ApplicationDefinitionSpec{Package: v1beta1.PackageIdentity{Digest: digest, Version: version}},
		})
}

// storeProvider writes one provider registration.
func storeProvider(t *testing.T, cluster dynamic.Interface, provider v1beta1.Provider) {
	t.Helper()
	store(t, cluster, kernelClass(t, "Provider"),
		api.Group+"/"+v1beta1.GroupVersion.Version, "Provider", &provider)
}

// storeEvent writes one event stamped at lastSeen.
func storeEvent(t *testing.T, cluster dynamic.Interface, name, namespace, subjectAPIVersion, subjectKind, subjectName string, lastSeen time.Time) {
	t.Helper()
	object := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion":    "v1",
		"kind":          "Event",
		"metadata":      map[string]any{"name": name, "namespace": namespace},
		"type":          "Warning",
		"reason":        "BackOff",
		"message":       name + " happened",
		"count":         int64(2),
		"lastTimestamp": lastSeen.UTC().Format(time.RFC3339),
		"involvedObject": map[string]any{
			"apiVersion": subjectAPIVersion, "kind": subjectKind, "namespace": namespace, "name": subjectName,
		},
	}}
	if _, err := cluster.Resource(eventClass).Namespace(namespace).Create(
		context.Background(), object, metav1.CreateOptions{}); err != nil {
		t.Fatalf("store event: %v", err)
	}
}

// failRead makes every list and get of one resource answer with a cluster
// failure, which is how the unreadable-source cases are shaped.
func failRead(t *testing.T, cluster dynamic.Interface, resource string) {
	t.Helper()
	fake, ok := cluster.(*dynamicfake.FakeDynamicClient)
	if !ok {
		t.Fatalf("cluster is %T, want the fake dynamic client", cluster)
	}
	failure := func(action k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("the cluster API is unreachable")
	}
	fake.PrependReactor("list", resource, failure)
	fake.PrependReactor("get", resource, failure)
}

// stubAudit answers the maintenance-origin read from a case's records.
type stubAudit struct {
	entries []identity.AuditEntry
	err     error
	objects []string
	verbs   []string
	results []string
	limits  []int
}

// RecentAuditEntriesForObject implements AuditReader and records what the
// reader asked for.
func (s *stubAudit) RecentAuditEntriesForObject(_ context.Context, object string, verbs, results []string, limit int) ([]identity.AuditEntry, error) {
	s.objects = append(s.objects, object)
	s.verbs = append(s.verbs, verbs...)
	s.results = append(s.results, results...)
	s.limits = append(s.limits, limit)
	return s.entries, s.err
}

// stubUsage answers the metric read from a case's samples.
type stubUsage struct {
	samples []ApplicationUsage
	err     error
}

// Usage implements UsageSource.
func (s *stubUsage) Usage(context.Context, identity.Session) ([]ApplicationUsage, error) {
	return s.samples, s.err
}

// readingValue reads one item through the reader and fails on a read failure.
func readingValue(t *testing.T, readings *Readings, session identity.Session, item string) any {
	t.Helper()
	reading, failure := readings.Read(context.Background(), session, extension.PageItem{ID: item})
	if failure != nil {
		t.Fatalf("read %q: %s (%s)", item, failure.Message, failure.Code)
	}
	return reading.Value
}

// readFailureOf reads one item and returns the failure it answered with.
func readFailureOf(t *testing.T, readings *Readings, session identity.Session, item string) *controlplane.Error {
	t.Helper()
	_, failure := readings.Read(context.Background(), session, extension.PageItem{ID: item})
	if failure == nil {
		t.Fatalf("read %q: want a failure, got none", item)
	}
	return failure
}
