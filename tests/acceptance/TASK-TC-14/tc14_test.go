// Package tasktc14 checks TASK-TC-14: from a degraded application with a ready
// Pod, the Pod runtime page opens that one Pod's log read and the read carries
// only the chosen Pod's lines; a log read the cluster cannot answer states its
// reason and leaves the Pod's containers and readiness readable, so returning
// to the application detail keeps the application's conditions visible; an
// identity that may not see the application reads none of its detail; and no
// task-manager page offers an application upgrade entry (TASK-AC-5,
// KOSD-C-64, KOSD-C-76, KOSD-C-59).
package tasktc14

import (
	"errors"
	"net/http"
	"sort"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/tsic404/kosd/api/v1beta1"
	"github.com/tsic404/kosd/pkg/controlplane"
	"github.com/tsic404/kosd/pkg/identity"

	"github.com/tsic404/kos-taskmanager/app"
	"github.com/tsic404/kos-taskmanager/tests/acceptance/fixtures"
)

// namespace is where the applications and their Pods live.
const namespace = "home"

// application is the degraded application the case walks into.
const application = "shop"

// otherApplication is a second application whose facts and lines must never
// reach the chosen application's reads.
const otherApplication = "reports"

// The target instance and its sibling: the first is the ready Pod the case
// narrows to, the second is the replica that is not ready and gives the
// application its degraded health.
const (
	targetPod  = "shop-1"
	siblingPod = "shop-2"
)

// The target Pod's containers, in the order the workload declares them.
const (
	webContainer = "web"
	apiContainer = "api"
)

// world is one degraded application with a ready Pod, its sibling replica, and
// a second application in the same namespace carrying its own lines.
type world struct {
	product *fixtures.Product
	logs    *fixtures.LogSource
}

func newWorld(t *testing.T) *world {
	t.Helper()
	cluster := fixtures.Cluster(t)

	fixtures.Application(t, cluster, fixtures.ApplicationOptions{
		Namespace: namespace, Name: application, Owner: "lin", Members: []string{"mei"},
		DefinitionRef: "shop",
		Health:        string(v1beta1.HealthStateDegraded),
		Conditions: []metav1.Condition{{
			Type: "Reconciled", Status: metav1.ConditionFalse,
			Reason: "ReplicaNotReady", Message: "一个副本尚未就绪",
		}},
		Rendered: []v1beta1.ObjectRef{{
			Group: "apps", Version: "v1", Kind: "Deployment", Namespace: namespace, Name: application,
		}},
	})
	fixtures.Application(t, cluster, fixtures.ApplicationOptions{
		Namespace: namespace, Name: otherApplication, Owner: "lin",
		Rendered: []v1beta1.ObjectRef{{
			Group: "apps", Version: "v1", Kind: "Deployment", Namespace: namespace, Name: otherApplication,
		}},
	})
	fixtures.Workload(t, cluster, namespace, application, map[string]string{"app": application})
	fixtures.Workload(t, cluster, namespace, otherApplication, map[string]string{"app": otherApplication})

	// The target Pod is ready while its sibling is not, which is what makes the
	// application degraded and the target instance readable at the same time.
	fixtures.RuntimePod(t, cluster, fixtures.PodOptions{
		Namespace: namespace, Name: targetPod, Labels: map[string]string{"app": application},
		Node: "node-a", Phase: "Running", Ready: true, Restarts: 2,
		StartedAt: fixtures.Now.Add(-30 * time.Minute),
		Containers: []fixtures.PodContainer{
			{Name: webContainer, Image: "registry.test/shop:2"},
			{Name: apiContainer, Image: "registry.test/shop-api:2"},
		},
	})
	fixtures.RuntimePod(t, cluster, fixtures.PodOptions{
		Namespace: namespace, Name: siblingPod, Labels: map[string]string{"app": application},
		Node: "node-a", Phase: "Running", Ready: false,
		Containers: []fixtures.PodContainer{{Name: webContainer, Image: "registry.test/shop:2"}},
	})
	fixtures.RuntimePod(t, cluster, fixtures.PodOptions{
		Namespace: namespace, Name: "reports-1", Labels: map[string]string{"app": otherApplication},
		Node: "node-b", Phase: "Running", Ready: true,
		Containers: []fixtures.PodContainer{{Name: webContainer, Image: "registry.test/reports:1"}},
	})

	logs := &fixtures.LogSource{ByContainer: map[string][]controlplane.LogLine{
		fixtures.LogKey(namespace, targetPod, webContainer): {
			{Timestamp: fixtures.Now.Add(-4 * time.Minute), Pod: targetPod, Container: webContainer, Message: "目标实例 web 的第一行"},
			{Timestamp: fixtures.Now.Add(-2 * time.Minute), Pod: targetPod, Container: webContainer, Message: "目标实例 web 的第二行"},
		},
		fixtures.LogKey(namespace, targetPod, apiContainer): {
			{Timestamp: fixtures.Now.Add(-3 * time.Minute), Pod: targetPod, Container: apiContainer, Message: "目标实例 api 的行"},
		},
		fixtures.LogKey(namespace, siblingPod, webContainer): {
			{Timestamp: fixtures.Now.Add(-1 * time.Minute), Pod: siblingPod, Container: webContainer, Message: "同应用其他副本的行"},
		},
		fixtures.LogKey(namespace, "reports-1", webContainer): {
			{Timestamp: fixtures.Now.Add(-1 * time.Minute), Pod: "reports-1", Container: webContainer, Message: "其他应用的行"},
		},
	}}
	return &world{
		product: fixtures.NewProductWith(t, cluster, fixtures.NewTrail(), nil, logs),
		logs:    logs,
	}
}

// addresses reads the Pod projection and log read addresses the page row names.
func (w *world) addresses(t *testing.T, session identity.Session) (string, string) {
	t.Helper()
	page := w.product.ReadPage(t, session, app.PagePods)
	var podsPath, logsPath string
	for _, row := range fixtures.ObjectsOf(t, fixtures.ValueOf(t, page, app.ItemPods), "applications") {
		if row["namespace"] == namespace && row["name"] == application {
			podsPath, _ = row["path"].(string)
		}
	}
	for _, row := range fixtures.ObjectsOf(t, fixtures.ValueOf(t, page, app.ItemPodLogs), "applications") {
		if row["namespace"] == namespace && row["name"] == application {
			logsPath, _ = row["path"].(string)
		}
	}
	if podsPath == "" || logsPath == "" {
		t.Fatalf("the Pod page carries no addresses for %s/%s: pods %q logs %q",
			namespace, application, podsPath, logsPath)
	}
	return podsPath, logsPath
}

// podNamed reads one Pod row of a projection answer.
func podNamed(t *testing.T, body map[string]any, name string) map[string]any {
	t.Helper()
	for _, item := range fixtures.ObjectsOf(t, body, "items") {
		if item["name"] == name {
			return item
		}
	}
	t.Fatalf("the projection carries no Pod %q: %v", name, body)
	return nil
}

// containerNames reads the container names of one projected Pod.
func containerNames(t *testing.T, item map[string]any) []string {
	t.Helper()
	names := make([]string, 0)
	for _, container := range fixtures.ObjectsOf(t, item, "containers") {
		name, _ := container["name"].(string)
		names = append(names, name)
	}
	return names
}

// messagesOf reads the messages of a log answer, sorted so the comparison does
// not depend on the order the containers were collected in.
func messagesOf(t *testing.T, body map[string]any) []string {
	t.Helper()
	raw, ok := body["lines"].([]any)
	if !ok {
		t.Fatalf("log read = %v, want a line list", body)
	}
	messages := make([]string, 0, len(raw))
	for _, entry := range raw {
		line, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("log line = %v, want an object", entry)
		}
		message, _ := line["message"].(string)
		messages = append(messages, message)
	}
	sort.Strings(messages)
	return messages
}

// detailRow reads the detail page as one session and picks the application's
// row of one item; false means the page shows no row for it.
func detailRow(t *testing.T, w *world, session identity.Session, id string) (map[string]any, bool) {
	t.Helper()
	status, body := w.product.Call(t, session, http.MethodGet, "/api/v1/pages/"+app.PageDetail, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("read the detail page as %q = %d %v, want 200", session.Username, status, body)
	}
	items, ok := body["items"].([]any)
	if !ok {
		t.Fatalf("detail page = %v, want its items", body)
	}
	for _, entry := range items {
		item, ok := entry.(map[string]any)
		if !ok || item["id"] != id {
			continue
		}
		value, ok := item["value"].(map[string]any)
		if !ok {
			t.Fatalf("item %q value = %v, want an object", id, item["value"])
		}
		for _, row := range fixtures.ObjectsOf(t, value, "applications") {
			if row["namespace"] == namespace && row["name"] == application {
				return row, true
			}
		}
		return nil, false
	}
	t.Fatalf("the detail page does not carry item %q", id)
	return nil, false
}

func TestLogReadNarrowedToPod__ReturnsOnlyThatPodsLines(t *testing.T) {
	world := newWorld(t)
	podsPath, logsPath := world.addresses(t, fixtures.OwningMember)

	// The projection still carries the ready target instance with both of its
	// containers, so the log read has a target the page can name.
	status, body := world.product.Call(t, fixtures.OwningMember, http.MethodGet, podsPath, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("Pod projection = %d %v, want 200", status, body)
	}
	target := podNamed(t, body, targetPod)
	if target["ready"] != true {
		t.Fatalf("target Pod ready = %v, want the ready instance", target["ready"])
	}
	if got := containerNames(t, target); len(got) != 2 || got[0] != webContainer || got[1] != apiContainer {
		t.Fatalf("target Pod containers = %v, want web and api", got)
	}

	// The read is narrowed to the chosen Pod: only its containers' lines come
	// back, and neither its sibling replica nor the other application appears.
	status, body = world.product.Call(t, fixtures.OwningMember, http.MethodGet, logsPath+"?pod="+targetPod, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("log read of %s = %d %v, want 200", targetPod, status, body)
	}
	ref, _ := body["application"].(map[string]any)
	if ref["namespace"] != namespace || ref["name"] != application {
		t.Fatalf("log read application = %v, want %s/%s", body["application"], namespace, application)
	}
	want := []string{"目标实例 api 的行", "目标实例 web 的第一行", "目标实例 web 的第二行"}
	if got := messagesOf(t, body); !equalStrings(got, want) {
		t.Fatalf("log lines = %v, want only %s's lines %v", got, targetPod, want)
	}
	for _, entry := range body["lines"].([]any) {
		line := entry.(map[string]any)
		if line["pod"] != targetPod {
			t.Fatalf("log line = %v, want a line of %s only", line, targetPod)
		}
		container, _ := line["container"].(string)
		if container != webContainer && container != apiContainer {
			t.Fatalf("log line container = %q, want one of the target Pod's containers", container)
		}
	}
}

func TestUnreadablePodLog__StatesReasonAndKeepsPodFactsReadable(t *testing.T) {
	world := newWorld(t)

	// The degraded application and the ready instance are distinguishable
	// before the log read fails: the health row carries the application's own
	// condition, the projection the Pod's own readiness.
	health, found := detailRow(t, world, fixtures.OwningMember, app.ItemDetailHealth)
	if !found {
		t.Fatalf("the detail page carries no health row for %s/%s", namespace, application)
	}
	if health["health"] != string(v1beta1.HealthStateDegraded) || health["phase"] != "Ready" {
		t.Fatalf("health row = %v, want a Ready application in Degraded health", health)
	}
	conditions, _ := health["conditions"].([]any)
	if len(conditions) == 0 {
		t.Fatalf("health row = %v, want the application's condition", health)
	}
	podsPath, logsPath := world.addresses(t, fixtures.OwningMember)
	status, body := world.product.Call(t, fixtures.OwningMember, http.MethodGet, podsPath, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("Pod projection = %d %v, want 200", status, body)
	}
	if ready := podNamed(t, body, targetPod)["ready"]; ready != true {
		t.Fatalf("target Pod ready = %v, want the ready instance", ready)
	}
	if ready := podNamed(t, body, siblingPod)["ready"]; ready != false {
		t.Fatalf("sibling Pod ready = %v, want the unready replica", ready)
	}

	// The cluster cannot answer the log read: the answer states the reason and
	// is not presented as an empty log.
	world.logs.Err = errors.New("kubelet 不可达")
	status, body = world.product.Call(t, fixtures.OwningMember, http.MethodGet, logsPath+"?pod="+targetPod, nil, nil)
	if status != http.StatusBadGateway {
		t.Fatalf("unreadable log read = %d %v, want 502", status, body)
	}
	failure := fixtures.Failure(t, body)
	if failure["code"] != controlplane.CodeClusterUnavailable {
		t.Fatalf("unreadable log failure = %v, want the cluster-unavailable code", failure)
	}
	if message, _ := failure["message"].(string); message == "" {
		t.Fatalf("unreadable log failure = %v, want a reason", failure)
	}
	if _, found := body["lines"]; found {
		t.Fatalf("unreadable log read carries %q, want no empty line list: %v", "lines", body)
	}

	// The Pod's containers and readiness stay readable, because the log read is
	// a separate read and never becomes the Pod's state.
	status, body = world.product.Call(t, fixtures.OwningMember, http.MethodGet, podsPath, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("Pod projection after the log failure = %d %v, want 200", status, body)
	}
	target := podNamed(t, body, targetPod)
	if got := containerNames(t, target); len(got) != 2 || got[0] != webContainer || got[1] != apiContainer {
		t.Fatalf("target Pod containers after the log failure = %v, want web and api", got)
	}
	if target["ready"] != true {
		t.Fatalf("target Pod ready after the log failure = %v, want true", target["ready"])
	}

	// Returning to the application detail keeps the application's conditions
	// and the log address the page offers.
	health, found = detailRow(t, world, fixtures.OwningMember, app.ItemDetailHealth)
	if !found || health["health"] != string(v1beta1.HealthStateDegraded) {
		t.Fatalf("health row after the log failure = %v (found %v), want the degraded state", health, found)
	}
	logsRow, found := detailRow(t, world, fixtures.OwningMember, app.ItemDetailLogs)
	if !found {
		t.Fatalf("the detail page carries no log row for %s/%s", namespace, application)
	}
	if path, _ := logsRow["path"].(string); path == "" {
		t.Fatalf("detail log row = %v, want its read address", logsRow)
	}
}

func TestIdentityWithoutVisibility__ReadsNoTargetDetail(t *testing.T) {
	world := newWorld(t)
	podsPath, logsPath := world.addresses(t, fixtures.OwningMember)
	absentPods := "/api/v1/pods/" + namespace + "/absent"
	absentLogs := "/api/v1/logs/" + namespace + "/absent"

	for _, session := range []identity.Session{fixtures.OtherMember, fixtures.Guest} {
		// The detail page shows no fact of an application the identity may not
		// see, on any item.
		page := world.product.ReadPage(t, session, app.PageDetail)
		for _, item := range page.Items {
			for _, row := range fixtures.ObjectsOf(t, fixtures.ValueOf(t, page, item.ID), "applications") {
				if row["namespace"] == namespace && row["name"] == application {
					t.Fatalf("%s reads item %q of an invisible application: %v", session.Username, item.ID, row)
				}
			}
		}

		// The direct reads answer as if the application were absent: the same
		// status and the same failure code as a missing application, and no
		// Pod or line list.
		hiddenStatus, hidden := world.product.Call(t, session, http.MethodGet, podsPath, nil, nil)
		absentStatus, absent := world.product.Call(t, session, http.MethodGet, absentPods, nil, nil)
		if hiddenStatus != absentStatus || fixtures.Failure(t, hidden)["code"] != fixtures.Failure(t, absent)["code"] {
			t.Fatalf("%s Pod read = %d %v, an absent application = %d %v, want the same answer",
				session.Username, hiddenStatus, hidden, absentStatus, absent)
		}
		if hiddenStatus != http.StatusNotFound {
			t.Fatalf("%s Pod read of an invisible application = %d %v, want 404", session.Username, hiddenStatus, hidden)
		}
		if _, found := hidden["items"]; found {
			t.Fatalf("%s Pod read carries an item list for an invisible application: %v", session.Username, hidden)
		}

		hiddenStatus, hidden = world.product.Call(t, session, http.MethodGet, logsPath+"?pod="+targetPod, nil, nil)
		absentStatus, absent = world.product.Call(t, session, http.MethodGet, absentLogs+"?pod="+targetPod, nil, nil)
		if hiddenStatus != absentStatus || fixtures.Failure(t, hidden)["code"] != fixtures.Failure(t, absent)["code"] {
			t.Fatalf("%s log read = %d %v, an absent application = %d %v, want the same answer",
				session.Username, hiddenStatus, hidden, absentStatus, absent)
		}
		if _, found := hidden["lines"]; found {
			t.Fatalf("%s log read carries lines of an invisible application: %v", session.Username, hidden)
		}
	}
}

func TestTaskManagerPages__OfferNoApplicationUpgradeEntry(t *testing.T) {
	world := newWorld(t)

	// The product contributes exactly the four surfaces TASK-C-1 through
	// TASK-C-3 name; an extra upgrade page would be a fifth.
	declared := world.product.Registry.Pages()
	ids := make([]string, 0, len(declared))
	for _, page := range declared {
		ids = append(ids, page.ID)
	}
	sort.Strings(ids)
	want := []string{app.PageApplications, app.PageDetail, app.PageOverview, app.PagePods}
	if !equalStrings(ids, want) {
		t.Fatalf("the product declares pages %v, want %v", ids, want)
	}

	// No page declares an upgrade or update action, and no item hands the
	// browser one: an entry is a control-plane write, so an absent write is an
	// absent entry. The overview's pending-upgrades item is a read of the state
	// TASK-C-1 names, not an entry, so only its actions are judged.
	forbidden := []string{"upgrade", "update", "升级应用", "更新应用"}
	for _, page := range declared {
		for _, action := range page.Actions {
			for _, word := range forbidden {
				if containsText(word, action.ID, action.Path) {
					t.Fatalf("page %q declares action %q %s naming %q", page.ID, action.ID, action.Path, word)
				}
			}
		}
		for _, item := range page.Items {
			for _, word := range forbidden {
				if containsText(word, item.Action) {
					t.Fatalf("page %q item %q declares action %q naming %q", page.ID, item.ID, item.Action, word)
				}
			}
			// Apart from the overview's read-only pending display, no surface of
			// the task manager names an application upgrade or update.
			if page.ID == app.PageOverview {
				continue
			}
			for _, word := range forbidden {
				if containsText(word, item.ID, item.Label, item.Reason) {
					t.Fatalf("page %q item %q (%s) names %q", page.ID, item.ID, item.Label, word)
				}
			}
		}
	}

	// The served pages carry the same absence: an item that offers a write has
	// a control-plane entry, and no entry names an upgrade.
	for _, id := range ids {
		page := world.product.ReadPage(t, fixtures.Owner, id)
		for _, item := range page.Items {
			for _, word := range forbidden {
				if containsText(word, item.Action) {
					t.Fatalf("served page %q item %q declares action %q naming %q", id, item.ID, item.Action, word)
				}
			}
			if item.Action == "" || item.Entry == nil {
				continue
			}
			for _, word := range forbidden {
				if containsText(word, item.Action, item.Entry.Path) {
					t.Fatalf("served page %q item %q entry %s %s names %q",
						id, item.ID, item.Entry.Method, item.Entry.Path, word)
				}
			}
		}
	}
}

// containsText reports whether any of the values contains word.
func containsText(word string, values ...string) bool {
	for _, value := range values {
		if len(value) > 0 {
			for index := 0; index+len(word) <= len(value); index++ {
				if value[index:index+len(word)] == word {
					return true
				}
			}
		}
	}
	return false
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
