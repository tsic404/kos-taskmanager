package app

import (
	"net/http"
	"testing"

	kosapp "github.com/tsic404/kosd/pkg/app"
	"github.com/tsic404/kosd/pkg/extension"
)

// TestDeclaration__ContributesOneAppAndTheFourPages pins KOSD-C-18: the packed
// declaration is the one window application, the four pages, no permissions,
// no dependencies and no retained data.
func TestDeclaration__ContributesOneAppAndTheFourPages(t *testing.T) {
	declaration := Declaration()
	if declaration.Identifier != Identifier || declaration.Version != Version ||
		declaration.FrameworkVersion != FrameworkVersion {
		t.Fatalf("declaration = %+v, want this package's identity", declaration)
	}
	if len(declaration.Contributions.Apps) != 1 || declaration.Contributions.Apps[0].ID != AppID {
		t.Fatalf("apps = %+v, want the one window application", declaration.Contributions.Apps)
	}
	pages := declaration.Contributions.Pages
	if len(pages) != 4 {
		t.Fatalf("pages = %d, want four", len(pages))
	}
	want := []string{PageOverview, PageApplications, PageDetail, PagePods}
	for index, id := range want {
		if pages[index]["id"] != id {
			t.Fatalf("page %d = %v, want %q", index, pages[index]["id"], id)
		}
	}
	if len(declaration.Dependencies.Components) != 0 {
		t.Fatalf("dependencies = %+v, want none", declaration.Dependencies)
	}
	if len(declaration.Permissions) != 0 {
		t.Fatalf("permissions = %+v, want none", declaration.Permissions)
	}
	if len(declaration.Retention) != 2 || declaration.Retention[0].Keep || declaration.Retention[1].Keep {
		t.Fatalf("retention = %+v, want no data kept", declaration.Retention)
	}
}

// TestManifest__NamesItsOwnOriginWindowAndIcon pins KOSD-C-73: the entry is the
// package's own HTTPS document, the window carries the declared defaults, and a
// UI-only application declares no permission.
func TestManifest__NamesItsOwnOriginWindowAndIcon(t *testing.T) {
	manifest := Manifest()
	if manifest.ID != AppID || manifest.Name != AppName || manifest.Version != Version || manifest.Icon != IconAsset {
		t.Fatalf("manifest = %+v, want the declared identity", manifest)
	}
	if manifest.Entry != EntryOrigin+"/"+DocumentAsset {
		t.Fatalf("entry = %q, want the package's own document", manifest.Entry)
	}
	if manifest.Window.Width != 1200 || manifest.Window.Height != 800 || manifest.Window.Mode != "single" ||
		!manifest.Window.Resizable {
		t.Fatalf("window = %+v, want the declared defaults", manifest.Window)
	}
	if len(manifest.Permissions) != 0 {
		t.Fatalf("permissions = %+v, want a UI-only application", manifest.Permissions)
	}
}

// TestOverviewPage__DeclaresSevenItemsEachOnItsOwnSource pins TASK-C-1 and
// KOSD-C-53: the seven items split the maintenance group by source, and the
// page offers no modification entry.
func TestOverviewPage__DeclaresSevenItemsEachOnItsOwnSource(t *testing.T) {
	page := OverviewPage()
	if page.ID != PageOverview || !page.ReadOnly || page.ReadOnlyReason != OverviewReason {
		t.Fatalf("page = %+v, want the read-only overview", page)
	}
	if len(page.Items) != 7 || len(page.Actions) != 0 {
		t.Fatalf("items = %d, actions = %d, want seven items and no action", len(page.Items), len(page.Actions))
	}
	wantSources := map[string]string{
		ItemNodesReady:          extension.PageSourceObject,
		ItemAbnormalObjects:     extension.PageSourceComputed,
		ItemPendingUpgrades:     extension.PageSourceComputed,
		ItemRecentEvents:        extension.PageSourceObject,
		ItemMaintenanceNodes:    extension.PageSourceObject,
		ItemMaintenanceOrigin:   extension.PageSourceDatabase,
		ItemMaintenanceAffected: extension.PageSourceComputed,
	}
	for _, item := range page.Items {
		if wantSources[item.ID] != item.Source {
			t.Fatalf("item %q source = %q, want %q", item.ID, item.Source, wantSources[item.ID])
		}
		if item.Reference != reference(item.ID) || item.Action != "" {
			t.Fatalf("item %q = %+v, want its own reference and no action", item.ID, item)
		}
	}
}

// TestApplicationsPage__DeclaresThreeReadsAndSevenEntriesWithNoUpgradeEntry
// pins TASK-C-2, KOSD-C-22 and APPSTORE-C-79/80: every modification entry names
// the control-plane write it submits, and neither upgrade nor update is one.
func TestApplicationsPage__DeclaresThreeReadsAndSevenEntries(t *testing.T) {
	page := ApplicationsPage()
	if page.ID != PageApplications || page.ReadOnly {
		t.Fatalf("page = %+v, want the writable applications page", page)
	}
	if len(page.Items) != 10 {
		t.Fatalf("items = %d, want three display items and seven entries", len(page.Items))
	}
	if len(page.Actions) != 7 {
		t.Fatalf("actions = %d, want seven", len(page.Actions))
	}
	wantActions := map[string]extension.Action{
		ActionStop:         {ID: ActionStop, Method: http.MethodPost, Path: PathActionRequests},
		ActionStart:        {ID: ActionStart, Method: http.MethodPost, Path: PathActionRequests},
		ActionRestart:      {ID: ActionRestart, Method: http.MethodPost, Path: PathActionRequests},
		ActionScale:        {ID: ActionScale, Method: http.MethodPost, Path: PathActionRequests},
		ActionResourceSpec: {ID: ActionResourceSpec, Method: http.MethodPut, Path: PathApplications + "/{name}?namespace={namespace}"},
		ActionUninstall:    {ID: ActionUninstall, Method: http.MethodDelete, Path: PathApplications + "/{name}?namespace={namespace}"},
		ActionReinstall:    {ID: ActionReinstall, Method: http.MethodPost, Path: PathActionRequests},
	}
	for _, action := range page.Actions {
		if wantActions[action.ID] != action {
			t.Fatalf("action %q = %+v, want %+v", action.ID, action, wantActions[action.ID])
		}
	}
	for _, item := range page.Items {
		if item.ID == "upgrade-applications" || item.ID == "application-update" {
			t.Fatalf("item %q is declared, want no upgrade or update entry", item.ID)
		}
	}
}

// TestControlPlaneAction__NamesOnlyTheLifecycleActionsTheEndpointAccepts pins
// KOSD-C-22 and KOSD-C-66: the five lifecycle entries map to the values the
// action endpoint accepts, and the resource writes do not pretend to be one.
func TestControlPlaneAction__NamesOnlyTheLifecycleActionsTheEndpointAccepts(t *testing.T) {
	cases := []struct {
		item string
		want string
		ok   bool
	}{
		{item: ActionStop, want: kosapp.ActionStop, ok: true},
		{item: ActionStart, want: kosapp.ActionStart, ok: true},
		{item: ActionRestart, want: kosapp.ActionRestart, ok: true},
		{item: ActionScale, want: kosapp.ActionScale, ok: true},
		{item: ActionReinstall, want: kosapp.ActionReinstall, ok: true},
		{item: ActionUninstall},
		{item: ActionResourceSpec},
	}
	for _, testCase := range cases {
		t.Run(testCase.item, func(t *testing.T) {
			got, ok := ControlPlaneAction(testCase.item)
			if ok != testCase.ok || got != testCase.want {
				t.Fatalf("ControlPlaneAction(%q) = %q, %v, want %q, %v", testCase.item, got, ok, testCase.want, testCase.ok)
			}
		})
	}
}

// TestDetailPage__DeclaresTheSevenDashC52ItemsAndIsReadOnly pins TASK-AC-4:
// six object-source items, one read-source log item, and no modification entry.
func TestDetailPage__DeclaresTheSevenDashC52ItemsAndIsReadOnly(t *testing.T) {
	page := DetailPage()
	if page.ID != PageDetail || !page.ReadOnly || page.ReadOnlyReason != DetailReason {
		t.Fatalf("page = %+v, want the read-only detail page", page)
	}
	if len(page.Items) != 7 || len(page.Actions) != 0 {
		t.Fatalf("items = %d, actions = %d, want seven items and no action", len(page.Items), len(page.Actions))
	}
	if page.Items[6].ID != ItemDetailLogs || page.Items[6].Source != extension.PageSourceRead {
		t.Fatalf("log item = %+v, want the read source", page.Items[6])
	}
}

// TestPodsPage__DeclaresOnlyTheProjectionLogsAndTheSingleDelete pins TASK-C-3
// and KOSD-F-20: the single Pod delete is the page's one write, and no create,
// spec write, terminal or port forward is declared.
func TestPodsPage__DeclaresOnlyTheProjectionLogsAndTheSingleDelete(t *testing.T) {
	page := PodsPage()
	if page.ID != PagePods || page.ReadOnly {
		t.Fatalf("page = %+v, want the Pod runtime page", page)
	}
	if len(page.Items) != 3 || len(page.Actions) != 1 {
		t.Fatalf("items = %d, actions = %d, want three items and one action", len(page.Items), len(page.Actions))
	}
	if action := page.Actions[0]; action.ID != ActionDeletePod || action.Method != http.MethodDelete ||
		action.Path != "/api/v1/pods/{namespace}/{name}/{pod}" {
		t.Fatalf("action = %+v, want the single Pod delete", action)
	}
}

// TestPageDocuments__RoundTripsTheDeclaredPages pins KOSD-C-18: the manifest's
// page payload is the same four declarations the readers serve.
func TestPageDocuments__RoundTripsTheDeclaredPages(t *testing.T) {
	documents := pageDocuments()
	if len(documents) != 4 {
		t.Fatalf("documents = %d, want four", len(documents))
	}
	for index, want := range []string{PageOverview, PageApplications, PageDetail, PagePods} {
		if documents[index]["id"] != want {
			t.Fatalf("document %d id = %v, want %q", index, documents[index]["id"], want)
		}
	}
}
