// TASK-TC-14 from the page side: the console's narrow window starts at the
// overview, walks the degraded application through its detail to the one ready
// instance, and reads that Pod's log through the control the page emits. The
// read is narrowed to the chosen Pod and carries only that Pod's containers'
// lines (KOSD-C-64); when the cluster cannot answer, the failure keeps its code
// and reason instead of becoming an empty log, the Pod's containers and
// readiness stay readable, and returning to the application detail keeps its
// conditions and log address (KOSD-C-76). An identity the projection does not
// list for the application reads none of its detail (KOSD-C-59), and no page
// offers an application upgrade entry (TASK-AC-2).

import assert from "node:assert/strict";
import test from "node:test";

import { HIDDEN_NOTE, createShell, renderShell } from "../../../assets/app.js";
import { ENTRY_DEFINITIONS, applicationRow, applicationsPage } from "../fixtures/applications.js";
import { applicationFacts, detailPage } from "../fixtures/detail.js";
import { logButtonOf, podBlockOf, servePods } from "../fixtures/pod-window.js";
import { deleteTarget, logRead, logRow, podFacts, podRead, podRow, podsPage } from "../fixtures/pods.js";
import { overviewPage } from "../fixtures/projection.js";
import { bootstrapWindow } from "../fixtures/window.js";

const REGISTRY = {
  items: [
    { id: "overview", title: "概览" },
    { id: "applications", title: "应用" },
    { id: "detail", title: "应用详情" },
    { id: "pods", title: "Pod 运行态" },
  ],
};

const DETAIL_HASH = "#/applications/home%2Fshop";
const PODS_HASH = "#/applications/home%2Fshop/pods";

const DEGRADED_CONDITION = {
  type: "Reconciled",
  status: "False",
  reason: "ReplicaNotReady",
  message: "一个副本尚未就绪",
};

// applications is the degraded application the journey starts from: Ready
// phase, Degraded health and the condition that says why (TASK-AC-5).
function applications() {
  return applicationsPage({
    applications: [applicationRow({ health: "Degraded", conditions: [DEGRADED_CONDITION] })],
  });
}

function detail() {
  return detailPage({
    applications: [
      applicationFacts({
        health: "Degraded",
        conditions: [DEGRADED_CONDITION],
      }),
    ],
  });
}

// pods lists the application and its own log address; the delete target is the
// same application, so the page's one write control is present and narrow.
function pods() {
  return podsPage({
    applications: [podRow({ name: "shop" })],
    logs: [logRow({ name: "shop" })],
    deleteTargets: [deleteTarget({ name: "shop" })],
  });
}

// podProjection is the application's Pods: shop-1 is the ready instance with
// both containers, shop-2 is the replica that makes the application degraded.
function podProjection() {
  return podRead({
    items: [
      podFacts({
        name: "shop-1",
        ready: true,
        containers: [
          { name: "web", image: "registry.test/shop:2" },
          { name: "api", image: "registry.test/shop-api:2" },
        ],
      }),
      podFacts({ name: "shop-2", node: "node-b", phase: "Pending", ready: false, restarts: 2 }),
    ],
  });
}

// targetLog is the read the narrowed address answers: only shop-1's web and api
// containers' lines, never the sibling replica's or another application's.
function targetLog() {
  return logRead({
    window: "15m0s",
    limit: 200,
    lines: [
      {
        pod: "shop-1",
        container: "web",
        timestamp: "2026-03-01T11:57:00Z",
        message: "目标实例 web 的第一行",
      },
      {
        pod: "shop-1",
        container: "api",
        timestamp: "2026-03-01T11:58:00Z",
        message: "目标实例 api 的行",
      },
    ],
  });
}

// boot opens the window at one address with every page and both scoped reads
// answered from one stand-in, so a case drives the DOM the reader sees.
async function boot({ hash = "", registry = REGISTRY, pages = {}, page = pods(), pod = podProjection(), log = targetLog() } = {}) {
  const fixture = bootstrapWindow({ hash });
  const server = servePods({
    registry,
    pages: { overview: overviewPage(), applications: applications(), detail: detail(), ...pages },
    page,
    pod,
    log,
  });
  const shell = createShell({ document: fixture.document, window: fixture.window, fetchFn: server.fetchFn });
  await shell.settle();
  return { fixture, calls: server.calls, shell };
}

// go follows an address the way a link click does: the hash changes and the
// window re-reads what that address names.
function go(fixture, hash) {
  fixture.window.location.hash = hash;
  fixture.dispatch("hashchange", {});
}

function hrefOf(html, selector) {
  const opening = new RegExp(`<a[^>]*${selector}[^>]*>`).exec(html);
  if (!opening) return null;
  const href = /href="([^"]*)"/.exec(opening[0]);
  return href ? href[1] : null;
}

// navRoutes reads the page surfaces the navigation currently offers.
function navRoutes(html) {
  return [...html.matchAll(/data-route="([^"]+)"/g)].map((match) => match[1]);
}

test("the narrow window walks from start to the ready instance and that Pod's log", async () => {
  const { fixture, calls, shell } = await boot({ hash: "", registry: REGISTRY });
  try {
    // From start: a window without an address opens the overview, and the four
    // declared surfaces are the only navigation entries.
    assert.match(fixture.root.innerHTML, /data-page="overview"/);
    assert.equal(fixture.window.location.hash, "#/overview");
    assert.deepEqual(navRoutes(fixture.root.innerHTML), ["overview", "applications", "detail", "pods"]);

    // The applications surface states the application's Ready phase and
    // Degraded health with the condition behind it, and links the detail.
    go(fixture, "#/applications");
    await shell.settle();
    const apps = fixture.root.innerHTML;
    assert.match(apps, /data-object="home\/shop" data-phase="Ready" data-health="Degraded"/);
    assert.match(apps, /ReplicaNotReady/);
    assert.match(apps, /一个副本尚未就绪/);
    const detailHref = hrefOf(apps, 'data-detail-link="home\\/shop"');
    assert.equal(detailHref, DETAIL_HASH);

    // The detail surface keeps the application's own condition and offers the
    // application's log address as a read, not a write.
    go(fixture, detailHref);
    await shell.settle();
    const detailPageHTML = fixture.root.innerHTML;
    assert.match(detailPageHTML, /data-page="detail"/);
    assert.match(detailPageHTML, /data-health-row="true" data-object="home\/shop" data-phase="Ready" data-health="Degraded"/);
    assert.match(detailPageHTML, /data-condition="Reconciled" data-status="False"/);
    assert.match(detailPageHTML, /一个副本尚未就绪/);
    assert.match(detailPageHTML, /data-log-path="\/api\/v1\/logs\/home\/shop"/);

    // The Pod surface is the instance the journey enters; its rows separate the
    // ready target from the unready sibling.
    const podsHref = hrefOf(detailPageHTML, 'data-route="pods"');
    assert.equal(podsHref, PODS_HASH);
    go(fixture, podsHref);
    await shell.settle();
    let html = fixture.root.innerHTML;
    assert.match(html, /data-page="pods"/);
    const target = podBlockOf(html, "shop-1");
    assert.match(target, /data-pod-ready="true"/);
    assert.match(target, /已就绪/);
    assert.match(target, /data-pod-container="web"/);
    assert.match(target, /data-pod-container="api"/);
    assert.match(podBlockOf(html, "shop-2"), /data-pod-ready="false"/);
    assert.match(podBlockOf(html, "shop-2"), /未就绪/);

    // The log control names the application's address narrowed to shop-1, and a
    // click reads exactly that address.
    const button = logButtonOf(html, "shop-1");
    assert.ok(button, "the ready instance offers its own log read");
    assert.equal(button.dataset.logPath, "/api/v1/logs/home/shop?pod=shop-1");
    fixture.dispatchRoot("click", { target: button, preventDefault() {} });
    await shell.settle();

    const reads = calls.filter((call) => call.url.startsWith("/api/v1/logs/"));
    assert.equal(reads.length, 1, "one log read ran");
    assert.equal(reads[0].url, "/api/v1/logs/home/shop?pod=shop-1", "the read keeps the Pod narrowing");
    assert.equal(reads[0].method, "GET");

    html = fixture.root.innerHTML;
    assert.match(html, /data-log-state="ready"/);
    assert.match(html, /data-log-window="15m0s"/);
    assert.match(html, /data-log-limit="200"/);
    const lines = [...html.matchAll(/data-log-line="true" data-pod="([^"]+)" data-container="([^"]+)"/g)];
    assert.deepEqual(
      lines.map((match) => [match[1], match[2]]),
      [
        ["shop-1", "web"],
        ["shop-1", "api"],
      ],
      "only the target Pod's containers' lines are rendered",
    );
    assert.match(html, /目标实例 web 的第一行/);
    assert.match(html, /目标实例 api 的行/);
    assert.ok(!html.includes("同应用其他副本的行"), "the sibling replica's line never appears");
    assert.ok(!html.includes("其他应用的行"), "another application's line never appears");

    // The read is separate from the Pod projection: the row keeps both
    // containers and its readiness after the read.
    assert.match(podBlockOf(html, "shop-1"), /data-pod-container="api"/);
    assert.match(podBlockOf(html, "shop-1"), /data-pod-ready="true"/);
  } finally {
    shell.channel.stop();
  }
});

test("an unreadable log read states its reason and keeps the Pod's containers and readiness", async () => {
  const { fixture, shell } = await boot({
    hash: DETAIL_HASH,
    log: () => ({ error: { code: "cluster_unavailable", message: "kubelet 不可达" } }),
  });
  try {
    assert.match(fixture.root.innerHTML, /data-health="Degraded"/, "the application is degraded before the failure");
    assert.match(fixture.root.innerHTML, /一个副本尚未就绪/);

    go(fixture, PODS_HASH);
    await shell.settle();
    assert.match(podBlockOf(fixture.root.innerHTML, "shop-1"), /data-pod-ready="true"/);
    assert.match(podBlockOf(fixture.root.innerHTML, "shop-1"), /data-pod-container="api"/);

    const button = logButtonOf(fixture.root.innerHTML, "shop-1");
    assert.ok(button);
    fixture.dispatchRoot("click", { target: button, preventDefault() {} });
    await shell.settle();

    let html = fixture.root.innerHTML;
    assert.match(html, /data-log-state="error"/);
    assert.match(html, /data-code="cluster_unavailable"/, "the control plane's code survives");
    assert.match(html, /日志不可读：kubelet 不可达/, "the reason is stated");
    assert.doesNotMatch(html, /data-empty="no-log-lines"/, "a failed read is not an empty log");
    assert.doesNotMatch(html, /data-log-line="true"/, "no line list stands in for the failure");

    // The Pod's own facts are another read and survive the log failure.
    assert.match(podBlockOf(html, "shop-1"), /data-pod-container="web"/);
    assert.match(podBlockOf(html, "shop-1"), /data-pod-container="api"/);
    assert.match(podBlockOf(html, "shop-1"), /data-pod-ready="true"/);
    assert.match(podBlockOf(html, "shop-2"), /data-pod-ready="false"/);

    // Returning to the application detail keeps its condition and log address.
    go(fixture, DETAIL_HASH);
    await shell.settle();
    html = fixture.root.innerHTML;
    assert.match(html, /data-page="detail"/);
    assert.match(html, /data-health-row="true" data-object="home\/shop" data-phase="Ready" data-health="Degraded"/);
    assert.match(html, /ReplicaNotReady/);
    assert.match(html, /data-log-path="\/api\/v1\/logs\/home\/shop"/);
    assert.doesNotMatch(html, /data-log-state="error"/, "the Pod log failure does not follow the reader to the detail");
  } finally {
    shell.channel.stop();
  }
});

test("an identity without the application's row reads none of its detail", async () => {
  const hiddenDetail = detailPage({ applications: [applicationFacts({ name: "reports" })] });
  const hiddenPods = podsPage({
    applications: [podRow({ name: "reports" })],
    logs: [logRow({ name: "reports" })],
    deleteTargets: [],
  });
  const { fixture, calls, shell } = await boot({
    hash: DETAIL_HASH,
    pages: { detail: hiddenDetail },
    page: hiddenPods,
    pod: podRead({ name: "reports", items: [podFacts({ name: "reports-1", node: "node-b" })] }),
  });
  try {
    let html = fixture.root.innerHTML;
    assert.doesNotMatch(html, /data-page="detail"/, "the detail page is absent");
    assert.doesNotMatch(html, /data-route="detail"/, "the detail entry is absent");
    assert.match(html, /data-page="unavailable"/);
    assert.match(html, new RegExp(HIDDEN_NOTE));
    assert.doesNotMatch(html, /data-object="home\/shop"/, "no target row stands in for the invisible one");
    assert.doesNotMatch(html, /shop 的/, "no target fact is shown");

    go(fixture, PODS_HASH);
    await shell.settle();
    html = fixture.root.innerHTML;
    assert.doesNotMatch(html, /data-page="pods"/, "the Pod page is absent");
    assert.match(html, /data-page="unavailable"/);
    assert.match(html, new RegExp(HIDDEN_NOTE));
    assert.doesNotMatch(html, /data-pod="shop-1"/, "no target Pod row is shown");

    // The window never even reads the target's scoped projections: its page
    // reads carry no row for the addressed application.
    assert.ok(!calls.some((call) => call.url === "/api/v1/pods/home/shop"));
    assert.ok(!calls.some((call) => call.url.startsWith("/api/v1/logs/home/shop")));
  } finally {
    shell.channel.stop();
  }
});

test("no task-manager page offers an application upgrade entry", () => {
  const rendered = [
    ["overview", "#/overview", overviewPage(), null],
    ["applications", "#/applications", applications(), null],
    ["detail", DETAIL_HASH, detail(), null],
    ["pods", PODS_HASH, pods(), { state: "ready", read: podProjection() }],
  ];
  for (const [id, hash, page, podState] of rendered) {
    const html = renderShell({
      hash,
      status: "connected",
      projection: { state: "ready", page },
      podState,
    });
    assert.match(html, new RegExp(`data-page="${id}"`));

    // An entry is a write: its action, path and label must not name an upgrade.
    const entries = [...html.matchAll(/<form[^>]*data-entry-item="[^"]*"[^>]*>/g)].map((match) => match[0]);
    for (const entry of entries) {
      assert.doesNotMatch(entry, /upgrade|update|升级|更新/, `${id} offers an upgrade entry: ${entry}`);
    }
    assert.doesNotMatch(html, /升级应用|更新应用/, `${id} names an application upgrade entry`);

    if (id === "overview") {
      // The overview's pending-upgrades item is a read of the state TASK-C-1
      // names, not a control: it stays text and offers no form.
      assert.match(html, /待处理升级/);
      assert.doesNotMatch(html, /data-entry-item=/, "the read-only overview offers no entry");
    }
    if (id === "detail") {
      assert.doesNotMatch(html, /<form/, "the read-only detail page offers no form");
    }
  }

  // Every declared entry is one of the seven lifecycle entries; an upgrade
  // action would be an eighth.
  const apps = renderShell({ hash: "#/applications", status: "connected", projection: { state: "ready", page: applications() } });
  const declared = ENTRY_DEFINITIONS.map(([, , action]) => action);
  const actions = [...apps.matchAll(/data-entry-action="([^"]+)"/g)].map((match) => match[1]);
  assert.ok(actions.length > 0, "the application page offers its lifecycle entries");
  for (const action of actions) {
    assert.ok(declared.includes(action), `the application page offers an undeclared action: ${action}`);
  }
});
