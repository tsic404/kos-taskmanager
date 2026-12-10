# kos-taskmanager

KOS 系统应用项目：运行视图 — 概览、应用、应用详情与运行中的 Pod。

- 设计：`tsic/kos-design` 仓的 `kos-taskmanager/`（范围、契约、验收、决策记录）
- 设计依据：`tsic/kos-design@19f6b81`

## 边界

- 只读运行状态与发起控制面动作；不拥有应用生命周期、卷与入口，不保存日志或事件。
- 浏览器不持有集群凭据：页面只经控制面 API 与自身应用令牌读写（`KOSD-F-9`、`KOSD-C-12`）。
- 本仓库交付一个独立扩展制品：装成系统组件后，其窗口应用出现在桌面，卸载或停用后消失（`KOSD-C-17`、`KOSD-AC-72`、`KOSD-AC-54`）。

## 现有实现

| 路径 | 职责 |
|---|---|
| `app/` | `App` 与扩展声明：唯一清单来源，字段集合按 `KOSD-C-73`、`KOSD-C-18` |
| `app/overview.go` | 概览页声明：七个条目及其来源类型与条目引用（`TASK-C-1`、`KOSD-C-53`） |
| `app/applications.go` | 应用页声明：三个展示条目与停止、启动、重启、扩缩容、资源规格、卸载、重装七个入口（`TASK-C-2`、`KOSD-C-22`） |
| `app/readings.go` | 页面读模型：按来源类型读取概览与应用页的条目（`KOSD-C-53`、`KOSD-C-64`、`KOSD-C-65`、`KOSD-C-82`、`KOSD-C-13`、`KOSD-C-59`） |
| `app/application_readings.go` | 应用读模型：已安装应用与健康、可安装条目、指标用量与按身份裁剪的入口目标（`APPSTORE-C-31`、`KOSD-C-59`、`KOSD-C-66`、`KOSD-C-67`） |
| `app/detail.go` | 应用详情页声明：健康、卷、入口、备份、漂移、事件与日志七个条目（`TASK-C-1`、`DASH-C-52`、`KOSD-C-64`） |
| `app/detail_readings.go` | 详情读模型：逐应用解析六类对象源条目，日志条目给出按应用读取的地址（`DASH-C-52`、`KOSD-C-40`、`KOSD-C-41`、`KOSD-C-43`、`KOSD-C-64`、`KOSD-C-59`） |
| `internal/artifact/` | 打包：读 `assets/`，经 kos-sdk 的 `packaging` 产出工件并用安装路径的检查自验（`SDK-C-3`、`SDK-C-4`） |
| `cmd/package/` | 构建入口：写 `dist/kos-taskmanager-<版本>.tar.gz` 与 `.digest` |
| `assets/` | 窗口文档与 UI 资产：入口文档、脚本、样式、图标与四个页面壳 |
| `assets/app.js` | 窗口引导：握手、按页面清单决定导航入口、读取投影并渲染（`DASH-C-22`） |
| `assets/api.js` | 控制面路径：页面清单、单页投影与条目声明的写请求，只带应用令牌（`KOSD-C-12`、`KOSD-C-75`） |
| `assets/router.js` | 四页路由：概览、应用、应用详情、Pod 运行态 |
| `assets/handshake.js` | 应用侧会话通道：`ready` / `init`、存活与未保存上报（`KOSD-C-75`、`KOSD-C-81`） |
| `assets/pages/` | 四个页面壳：概览、应用、详情与 Pod 页按控制面投影逐项渲染（`TASK-C-1`、`TASK-C-2`、`TASK-C-3`、`DASH-C-52`） |
| `tests/shell/` | 窗口引导、握手、路由与控制面路径的 Node 单测 |
| `tests/acceptance/fixtures/` | 装配：把本仓打出的包装进一次性集群对象集、审计桩、账号会话与控制面读写接口，供运行验收读取页面并提交动作 |
| `tests/acceptance/` | 跨组件、页面外壳与打包的运行验收；由 `make integration` 运行，不计入单测覆盖率 |
| `app/*_test.go` | 页面声明、读模型与读取规则的原生 Go 单测：假动态客户端，不触网、不启服务 |
| `cmd/package/main_test.go` | 打包入口：写出归档与摘要、缺件拒绝与退出状态 |
| `internal/artifact/artifact_test.go` | 资产枚举、打包与自验契约 |
| `cmd/coverage-check/` | 覆盖率门禁：按原始分子/分母判定，未加载的资产直接拒绝 |

## 清单

`app.Declaration()` 是打包与用例共用的唯一声明：

- 扩展 `kos-taskmanager`，贡献一个窗口 `App`、一张只读的 `overview` 页面（七个条目）、一张可写的 `applications` 页面（三个展示条目与七个修改入口）与一张只读的 `detail` 页面（七个条目）；无对象类、控制器与设置项。
- `Page` 是服务端数据投影：条目按来源类型读取；概览不声明动作，应用页的每个修改入口声明它落到的控制面写请求（`KOSD-C-53`、`KOSD-C-22`、`KOSD-C-18`）。
- 概览的五个展示组落在七个条目上——节点就绪、异常对象、待处理升级、最近事件、维护中的节点、维护归属与维护受影响的应用；维护组拆成三项，因为节点事实、审计归属与受影响应用分别是三种来源类型。
- 应用页的展示条目是已安装应用与健康、可安装条目与资源占用；修改入口是停止、启动、重启、扩缩容、资源规格、卸载与重装。重装在 Provider 崩溃且依赖应用 Degraded 时按当前 spec 重新应用一次，用户 spec、既有卷与入口的存续不变（`KOSD-C-56`）。升级与更新提示不在本页（`APPSTORE-C-79`、`APPSTORE-C-80`）。
- 详情页的条目是健康、卷、入口、备份、漂移、事件与日志：前六项读自应用与关联对象的投影，日志是读取源。页面不声明修改入口，写操作留在应用页与各产品（`DASH-C-52`、`KOSD-C-53`）。
- `App` 必填项齐全；`entry` 是独立 origin 上的 HTTPS 文档地址，与控制台不同源；`permissions` 为空数组，`backend` 与 `deepLinks` 缺席（UI-only）。
- 卸载保留语义：`apps` 与 `pages` 贡献删除，无外部资源；包不拥有任何数据。

入口 origin 由部署映射到本包资产（`https://taskmanager.apps.kos.tsic.top`）；控制台按扩展、应用、版本与包摘要签发短期资产地址（`KOSD-C-73`）。

概览页的数据面在控制面：窗口按 `GET /api/v1/pages/overview` 读取该页投影，每项带来源类型、来源与观测时间；写方法对该读接口返回 405。窗口不直连集群 API，也不在浏览器内重算聚合规则（`KOSD-C-12`、`KOSD-C-53`）。

窗口按 `GET /api/v1/pages` 读取当前会话可见的页面清单：清单里没有的页面，导航入口与正文都不出现，窗口转到第一个可见页面；投影读不出来时页面给出原因，不以空结果冒充没有数据（`KOSD-C-13`、`KOSD-C-59`）。概览逐项显示来源类型、观测时间与控制面给出的陈旧标记，聚合项显示判定规则，页面明示只读及其原因且不提供任何修改入口（`TASK-C-1`、`KOSD-C-53`）。

应用页的数据面同样在控制面：读取 `GET /api/v1/pages/applications` 得到已安装应用与健康、可安装条目与资源占用，并逐项给出每个修改入口当前可作用的应用。入口按 `KOSD-C-59` 的角色与所有权裁剪：Owner 与拥有该应用的 Member 得到目标，被列名但不拥有该应用的 Member 与 Guest 得不到；停止、启动、重启与扩缩容落到 `POST /api/v1/action-requests`，资源规格与卸载落到 `/api/v1/resources/Application/{name}`，直接调用由控制面按同一规则拒绝（`KOSD-AC-16`、`KOSD-AC-61`）。指标源未接入时资源占用标为不可测量并给出原因，不呈现零用量。

窗口按应用页投影逐项渲染：每项给出源类型、来源、观测时间与控制面给出的陈旧标记，空列表给出原因；已安装行取应用对象自己的属主、阶段、健康、暂停标记与条件；七个修改入口按各自 `applications` 目标列表逐行出现，目标列表为空即不出现，页面不自行放宽。扩缩容以目标行的 `replicas` 起算，资源规格以目标行的 `resources` 起算，卸载以目标行的 `resourceVersion` 作 `If-Match`。资源规格提交先读取该应用对象，只把改动过的字段并入当前 spec 再 `PUT`，版本前置条件同样取读到的 `resourceVersion`；读到的配置含敏感值掩码时拒绝提交并说明键名，绝不把掩码写回对象；生命周期动作的结果不从页面本地推断，而是在写入后重新读取投影，从应用对象的阶段与条件呈现，页面不引入任务记录。重装入口只在应用处于已安装或失败阶段时给出目标，提交的是控制面接受的重装动作值，页面不硬编码动作名。页面不声明升级与更新提示入口，控制面投影即使携带这类条目也不渲染（`APPSTORE-C-79`、`APPSTORE-C-80`）。
详情页的数据面也在控制面：读取 `GET /api/v1/pages/detail` 得到每个可见应用的六类事实行与一条日志读地址。一次页面读取不指名单个对象，所以每项按应用分行并带命名空间与名称；看不到该应用的身份拿不到它的行，也就看不到它的详情（`KOSD-C-59`、`KOSD-AC-16`）。卷行给出卷对象的移动性、容量、绑定节点与状态，解析不到的声明保留为未解析；入口行只含以其为目标应用的入口；备份行是选择器覆盖该应用的策略；漂移行取应用自身的漂移记录与漂移策略；事件行是控制面事件窗口内以该应用为对象的事件，按时间倒序（`KOSD-C-40`、`KOSD-C-41`、`KOSD-C-43`、`KOSD-C-64`、`KOSD-AC-59`）。

日志不落页面投影：日志行按应用在读取时从 `GET /api/v1/logs/{namespace}/{name}` 读出，时间窗与行数由控制面限制，超限保留最新行并标出截断位置，不保存、不提供全量下载；来源不可达时给出原因而不是空结果，看不到该应用的身份得到与对象不存在相同的拒绝（`KOSD-C-64`、`KOSD-C-59`）。停用或卸载组件后，详情页与窗口入口一起消失，其他组件的页面不受影响（`KOSD-AC-54`）。

## 构建与运行

```sh
make lint         # gofmt 检查、go vet、ES 模块语法检查
make test         # Go 单测与运行验收，以及 Node 页面壳用例
make integration  # 只跑跨组件运行验收（tests/），-v，具名结果
make coverage     # 单测覆盖率门禁：Go 语句与 Node 资产行均 ≥ COVERAGE_MIN（默认 80）
make package      # 产出 dist/ 下的包与摘要
```

本地查看页面壳：把仓库根目录用静态文件服务打开 `assets/index.html`。未带控制台来源时窗口按独立预览运行，只渲染页壳与路由，不读取任何数据。

## 单测覆盖率与 CI

覆盖率只计单测，集成与运行验收不计入分子分母：

- **Go 分母**：`./app`、`./internal/...`、`./cmd/package` 的自有生产语句。`./tests/...` 是运行验收，`cmd/coverage-check` 是构建门禁工具，两者都不计入。`make go-coverage` 用 `-coverpkg` 只计量这些包，并且只运行它们的单测。
- **Node 分母**：`assets/` 下递归枚举的全部 `.js` 资产，与打包器装入的集合相同；`.html`、`.css`、`.svg` 没有可执行行，不计。`tests/**` 不在分母。未出现在 LCOV 报告里的资产说明用例从未加载它，门禁直接失败，而不是让它从分母消失。
- **判定**：`cmd/coverage-check` 读取原始 `coverprofile` 与 LCOV，按精确分子/分母比较阈值，并逐文件打印分子/分母；不读 `go tool cover -func` 已取整的百分比。

合并基 `5944b988` 与本分支在同一命令、同一口径下的实测（原始计数）：

| 口径 | 合并基 `5944b988` | 本分支 |
|---|---|---|
| Go 单测语句 | 0/572 = 0%（合并基无生产代码单测） | 525/579 = 90.6736%（分母 +7 来自 `cmd/package` 可测的 `command` 入口与帮助分支） |
| Node 资产行 | 2619/2702 = 96.9282% | 2619/2702 = 96.9282% |

CI 在 `pull_request → main` 与 `push → main` 运行 `make lint`、`make coverage`（`COVERAGE_MIN=80`）、`make integration` 与 `make package`，并上传 `build/coverage`。这是仓库内实际运行的检查；默认分支的分支保护当前未配置必需状态检查，本 PR 不修改平台保护规则。

## 旧项到判据的映射

旧验收入口是 `tests/acceptance/<TC>/` 下的 Go 与 Node 用例；下表把每个旧项落到冻结 AC/TC、可判定的用例或保留的集成证据。`文件::用例` 中的文件均在 `tests/acceptance/` 下，除注明为 `app/`、`cmd/`、`internal/` 的新增单测。

| 旧项 | 冻结判据 | 本仓证据 |
|---|---|---|
| TASK-TC-1 | TASK-AC-1 | `TASK-TC-1/tc1_test.go::TestTASKTC1TheOverviewDeclaresOneItemPerSource`、`::TestTASKTC1EveryItemCarriesItsObservationAndFreshness`、`::TestTASKTC1AggregatesFollowTheDeclaredRules`、`::TestTASKTC1TheRecentEventsAreTheWindowNewestFirst`、`::TestTASKTC1MaintenanceCarriesOriginAndAffectedApplications`、`::TestTASKTC1VisibilityTrimsWhatEachIdentityReads`；页面侧 `TASK-TC-1/overview-page.test.js`、`overview-entry.test.js`；隔离单测 `app/page_readers_test.go::TestRead__DispatchesEachDeclaredItemToItsOwnProjection`、`TestNodesReady__CountsOnlyNodesCarryingAReadyCondition`、`TestAbnormalObjects__FindsUnhealthyObjectsAndTrimsInvisibleApplications`、`TestPendingUpgrades__ReportsEveryUnsettledStateAndSkipsTheSettledOnes`、`TestRecentEvents__KeepsOnlyTheWindowNewestFirstAndTrimsByVisibility`、`TestMaintenanceAffected__ListsNodeLocalApplicationsPerCordonedNode` |
| TASK-TC-2 | TASK-AC-1 | `TASK-TC-2/tc2_test.go::TestTASKTC2TheOverviewOffersNoModificationEntry`、`::TestTASKTC2WriteMethodsAreRefusedOnTheReadInterface`、`::TestTASKTC2TheObjectsAndProjectionStayUnchanged`；页面侧 `TASK-TC-2/overview-readonly.test.js`；声明单测 `app/declaration_test.go::TestOverviewPage__DeclaresSevenItemsEachOnItsOwnSource` |
| TASK-TC-3 | TASK-AC-2 | `TASK-TC-3/tc3_test.go::TestTASKTC3ThePageDeclaresThreeReadsAndSevenEntries`、`::TestTASKTC3TheFourIdentitiesReceiveTheirOwnEntries`、`::TestTASKTC3DirectCallsAreJudgedByTheControlPlane`、`::TestTASKTC3TheFourActionsLeaveDistinctAuditRecords`；页面侧 `TASK-TC-3/applications-page.test.js`；隔离单测 `app/page_readers_test.go::TestRead__DispatchesEachDeclaredItemToItsOwnProjection`、`TestEntryTargets__HidesApplicationsTheSessionMayNotWrite`、`TestEntryTargets__StartsFromTheSpecAndTheProjection`、`TestInstalledApplications__RendersTheObjectFactsAndKeepsAnUninstallingRow`、`app/reading_rules_test.go::TestMayWriteApplication__FollowsTheRoleAndOwnershipRule` |
| TASK-TC-4 | TASK-AC-2 | `TASK-TC-4/tc4_test.go::TestTASKTC4ThePageDeclaresNoUpgradeEntry`、`::TestTASKTC4TheServedPageCarriesNoHigherVersion`、`::TestTASKTC4TheCatalogueStillOffersTheHigherVersion`；页面侧 `TASK-TC-4/applications-no-upgrade.test.js`；声明单测 `app/declaration_test.go::TestApplicationsPage__DeclaresThreeReadsAndSevenEntries` |
| TASK-TC-5 | TASK-AC-2 | `TASK-TC-5/tc5_test.go::TestTASKTC5NoMetricSourceIsUnmeasurable`、`::TestTASKTC5AFailingSourceIsUnmeasurable`、`::TestTASKTC5AConnectedSourceReportsItsSamples`；页面侧 `TASK-TC-5/applications-usage.test.js`；隔离单测 `app/page_readers_test.go::TestApplicationUsage__StatesAnAbsentOrFailingSourceAndReportsSamples` |
| TASK-TC-6 | TASK-AC-2 | `TASK-TC-6/tc6_test.go::TestTASKTC6TheResourceEntryWritesTheApplicationSpec`、`::TestTASKTC6TheUninstallEntryKeepsTheApplicationUntilItIsGone`；页面侧 `TASK-TC-6/applications-entries.test.js`；隔离单测 `app/page_readers_test.go::TestEntryTargets__StartsFromTheSpecAndTheProjection`、`app/reading_rules_test.go::TestTargetOf__StartsFromTheSpecAndTheReconcilerProjection`。卸载预检/取消/确认缺口见下节 |
| TASK-TC-13 | TASK-AC-2 | `TASK-TC-13/tc13_test.go::TestTASKTC13TheReinstallEntrySubmitsTheCurrentSpec`；页面侧 `TASK-TC-13/applications-reinstall.test.js`；隔离单测 `app/reading_rules_test.go::TestActionable__OffersEachActionOnlyInTheStatesTheControlPlaneAccepts` |
| TASK-TC-7 | TASK-AC-3 | `TASK-TC-7/tc7_test.go::TestTASKTC7ThePodPageDeclaresTheProjectionLogAndDelete`、`::TestTASKTC7TheProjectionListsOnlyTheAddressedApplicationsPods`、`::TestTASKTC7ThePerPodLogReadCoversOnlyThatPodsContainers`、`::TestTASKTC7AnOverLimitPerPodLogReadStatesItsWindowBoundAndCut`；页面侧 `TASK-TC-7/pods-page.test.js`；隔离单测 `app/declaration_test.go::TestPodsPage__DeclaresOnlyTheProjectionLogsAndTheSingleDelete`、`app/page_readers_test.go::TestPodProjectionItem__ListsVisibleApplicationsWithTheirProjectionAndStopReason` |
| TASK-TC-8 | TASK-AC-3 | `TASK-TC-8/tc8_test.go::TestTASKTC8DeletingOnePodFromThePageKeepsTheDesiredState`、`::TestTASKTC8ARepeatedDeleteOfTheSamePodHasOneEffect`、`::TestTASKTC8NoPodCreateSpecWriteTerminalOrPortForwardInterfaceExists`；页面侧 `TASK-TC-8/pods-delete.test.js`；隔离单测 `app/page_readers_test.go::TestPodDeleteItem__OffersOnlyAnOwnedAndDeletableApplication`。替代实例由夹具种入，见下节 |
| TASK-TC-9 | TASK-AC-3 | `TASK-TC-9/tc9_test.go::TestTASKTC9TheDeleteEntryFollowsTheApplicationsWriteRole`、`::TestTASKTC9ADirectDeleteWithoutTheWriteRoleIsRefusedAndKeepsThePod`；页面侧 `TASK-TC-9/pods-entries.test.js` |
| TASK-TC-10 | TASK-AC-3 | `TASK-TC-10/tc10_test.go::TestTASKTC10AStoppedApplicationAnswersAnEmptyListWithItsReason`、`::TestTASKTC10AStoppedApplicationOffersNoDeleteEntry`；页面侧 `TASK-TC-10/pods-stopped.test.js`；隔离单测 `app/reading_rules_test.go::TestPodDeletable__RefusesStoppedUninstallingAndDeletingApplications` |
| TASK-TC-11 | TASK-AC-3 | `TASK-TC-11/tc11_test.go::TestTASKTC11AnUnreachableRuntimeIsUnreadableWithAReason`、`::TestTASKTC11ARejectedCredentialIsItsOwnReason`；页面侧 `TASK-TC-11/pods-unreachable.test.js` |
| TASK-TC-12 | TASK-AC-4 | `TASK-TC-12/tc12_test.go::TestTASKTC12TheDetailPageDeclaresTheItemsDashC52Lists`、`::TestTASKTC12EachItemResolvesForTheAddressedApplication`、`::TestTASKTC12TheStaleMarkFollowsTheFreshnessBound`、`::TestTASKTC12AnIdentityThatCannotSeeTheApplicationGetsNoRow`、`::TestTASKTC12LogsAreReadPerApplicationWithinTheBounds`、`::TestTASKTC12AnUnreadableLogSourceStatesTheReason`、`::TestTASKTC12AnInvisibleApplicationReadsNoLogs`、`::TestTASKTC12DisablingTheComponentWithdrawsThePageOnly`；页面侧 `TASK-TC-12/detail-page.test.js`；隔离单测 `app/declaration_test.go::TestDetailPage__DeclaresTheSevenDashC52ItemsAndIsReadOnly` 与 `app/page_readers_test.go::TestDetailHealthItem__RendersEachVisibleApplicationsOwnHealth`、`::TestDetailVolumesItem__KeepsUnresolvedDeclarationsAndResolvedFacts`、`::TestDetailIngressItem__ListsOnlyEndpointsThatTargetTheApplication`、`::TestDetailBackupItem__SelectsCoveringPoliciesAndReportsInvalidSelectors`、`::TestDetailDriftItem__RendersThePolicyAndTheRecordedEntries`、`::TestDetailEventsItem__GroupsTheWindowEventsNewestFirstAndBoundsEachRow`、`::TestDetailLogsItem__NamesThePerApplicationLogRead` |
| TASK-TC-14 | TASK-AC-5 | `TASK-TC-14/tc14_test.go::TestLogReadNarrowedToPod__ReturnsOnlyThatPodsLines`、`::TestUnreadablePodLog__StatesReasonAndKeepsPodFactsReadable`、`::TestIdentityWithoutVisibility__ReadsNoTargetDetail`、`::TestTaskManagerPages__OfferNoApplicationUpgradeEntry`；页面侧 `TASK-TC-14/log-round-trip.test.js` |
| TASK-TC-15 | TASK-AC-6 | **无证据（未实现）**，见下节 |
| KOSD-TC-110 | KOSD-AC-54 | `KOSD-TC-110/tc110_test.go::TestKOSDTC110DisableWithdrawsTheApplicationAndEnableRestoresIt`、`::TestKOSDTC110ThePackageOwnsNothingADisableCouldStop` |
| KOSD-TC-155 | KOSD-AC-72 | `KOSD-TC-155/tc155_test.go::TestKOSDTC155ThePackageInstallsAsOneApplication`、`::TestKOSDTC155TheKernelLoadsThePackedArtifact`、`::TestKOSDTC155TheShellRefusesOnlyTheManifestsPermissions`、`::TestKOSDTC155InstallUninstallReinstall`、`::TestKOSDTC155DigestCoversTheManifestAndEveryAsset`、`::TestKOSDTC155ReadBudgetRejectsTheWholePackage`；页面侧 `KOSD-TC-155/page-shells.test.js`。这里只证明本包自己的装载/撤除/恢复，不是跨产品装卸或文件卷授权 |
| KOSD-TC-168 | KOSD-F-20 | `TASK-TC-8/tc8_test.go::TestTASKTC8NoPodCreateSpecWriteTerminalOrPortForwardInterfaceExists`；页面侧 `TASK-TC-7/pods-page.test.js::the page offers no Pod create, spec write, terminal or port forward control` |
| KOSD-TC-102 | KOSD-F-9 | `KOSD-TC-155/page-shells.test.js::the shell holds no console session material`（浏览器侧不持有会话材料；控制面拒绝属 kosd 契约） |
| KOSD-TC-5 | KOSD-F-16 | **部分证据**：本包自己的贡献撤除——`KOSD-TC-110/tc110_test.go::TestKOSDTC110DisableWithdrawsTheApplicationAndEnableRestoresIt`、`KOSD-TC-155/tc155_test.go::TestKOSDTC155InstallUninstallReinstall` 证明本包的窗口应用与页面在停用/卸载后不存在。冻结判据余下的「未声明贡献拒读且写入被拒绝」「未安装时对象类、设置项、能力都不存在」是扩展宿主证据（`kosd/verification/extensions.md#kosd-tc-5`，P0），本包不声明对象类、设置项或能力，无法提供这些断言；剩余缺口见下节 |

## 已知缺口与本轮范围

- **TASK-AC-6 / TASK-TC-15（P1）未实现。** 冻结 `TASK-C-5`、`KOSD-C-76` 要求 Pod 属性显示实际使用的服务账号及命名空间，读不到时标为未知、不补 `default`；当前固定的 kosd `PodProjection` 未暴露该字段，`assets/pages/pods.js` 也没有身份行。本 PR 不发明接口、不写无法成立的断言。责任方：kosd 的 Pod 投影提供字段，本仓 Pod 页负责呈现与拒绝。需按设计/跟踪流程登记后实施。
- **TASK-TC-6 的卸载预检、取消与确认（`KOSD-C-122`）未实现。** `assets/pages/applications.js` 当前直接发 `DELETE`，证据只覆盖 If-Match、可见性与卸载期间列表保留；预检区分保留卷与撤除项、取消无副作用、确认后执行仍为既有行为缺口，需独立设计/实现。
- **TASK-TC-8 的替代实例是夹具种入的。** 用例证明页面删后重新读取列表并显示替代行；真实运行内核创建替代实例属 kosd 的运行证据，不在本 PR 声称范围。
- **TASK-TC-4 的应用中心侧证据不在本仓。** 本仓只证明任务管理器页面不出现升级/更新入口；应用中心出现目标版本与更新提示属 `kos-appstore` 验收。
- **KOSD-TC-5 只取得部分证据。** 本仓只证明本包的窗口应用与页面在停用/卸载后不存在（`KOSD-AC-54`、`KOSD-AC-72` 的本包部分）。未声明贡献的拒读/拒写，以及未安装时对象类、设置项与能力都不存在，是 `kosd/verification/extensions.md#kosd-tc-5`（P0）的扩展宿主判据；本包不声明这些贡献，无法在本仓证明，不得记为本仓已覆盖。

## 迁移与清理记录

- **迁移前检索（合并基 `5944b988`）**：`git ls-files '*.sh'` 为空；`git grep -n '^| *TC'` 未命中 Markdown TC 表行；旧验收入口只有 `tests/acceptance/<TC>/` 的 Go/Node 用例，`git grep -n 'tests/acceptance'` 命中 Makefile、README、`tests/shell/api.test.js` 与用例内部装配引用。
- **替代关系**：可隔离的页面声明与读取规则已迁到 `app/`、`cmd/package`、`internal/artifact` 的原生单测（`dynamicfake` 假客户端，无网络、无服务、无集群）；只能经控制面、页面壳与打包路径验证的性质保留在 `tests/acceptance/` 作为独立集成证据，由 `make integration` 在 CI 运行。
- **清理结果**：`make acceptance` 目标与 README 中对应命令已移除，改由 `make integration`；`tests/acceptance/` 保留为具名运行验收，不按 `*.sh` 批量删除，未发现需要删除的产品/安装/运维/构建脚本。迁移后 `git grep -n 'make acceptance'` 为空；`git grep -n 'tests/acceptance'` 仅剩 Makefile 的测试目标、README 与验收用例自身的夹具引用。

## 依赖

- kos-sdk：清单结构、打包与安装路径检查（`SDK-C-1`、`SDK-C-3`、`SDK-C-4`）。
- kos-dashboard：窗口与页面宿主；验收用例经它的应用注册表与资产存储判断装载、卸载与停用后的可见性。
- kosd：控制面 API、Pod 投影与动作（`KOSD-C-12`、`KOSD-C-76`、`KOSD-C-77`）。
