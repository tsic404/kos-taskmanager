# kos-taskmanager 测试、覆盖率与用例映射

本页承载从根 README 移出的测试命令、覆盖率口径、旧验收项映射与迁移记录。

## 构建与运行

```sh
make lint         # gofmt 检查、go vet、ES 模块语法检查
make test         # Go 单测与运行验收，以及 Node 页面壳用例
make integration  # 只跑跨组件运行验收（tests/），-v，具名结果
make coverage     # 单测覆盖率门禁：Go 语句与 Node 资产行均 ≥ COVERAGE_MIN（默认 80）
make package      # 产出 dist/ 下的包与摘要
```

## 单测覆盖率与 CI

覆盖率只计单测，集成与运行验收不计入分子分母：

- **Go 分母**：`./app`、`./internal/...`、`./cmd/package` 的自有生产语句。`./tests/...` 是运行验收，`cmd/coverage-check` 是构建门禁工具，两者都不计入。`make go-coverage` 用 `-coverpkg` 只计量这些包，并且只运行它们的单测。
- **Node 分母**：`assets/` 下递归枚举的全部 `.js` 资产，与打包器装入的集合相同；`.html`、`.css`、`.svg` 没有可执行行，不计。`tests/**` 不在分母。未出现在 LCOV 报告里的资产说明用例从未加载它，门禁直接失败，而不是让它从分母消失。
- **判定**：`cmd/coverage-check` 读取原始 `coverprofile` 与 LCOV，按精确分子/分母比较阈值，并逐文件打印分子/分母；不读 `go tool cover -func` 已取整的百分比。

迁移时的合并基 `5944b988` 与迁移后的提交在同一命令、同一口径下的实测（原始计数）：

| 口径 | 合并基 `5944b988` | 迁移后 |
|---|---|---|
| Go 单测语句 | 0/572 = 0%（合并基无生产代码单测） | 525/579 = 90.6736%（分母 +7 来自 `cmd/package` 可测的 `command` 入口与帮助分支） |
| Node 资产行 | 2619/2702 = 96.9282% | 2619/2702 = 96.9282% |

CI 在 `pull_request → main` 与 `push → main` 运行 `make lint`、`make coverage`（`COVERAGE_MIN=80`）、`make integration` 与 `make package`，并上传 `build/coverage`。这是仓库内实际运行的检查；默认分支的分支保护当前未配置必需状态检查，本次迁移不修改平台保护规则。

## 旧项到判据的映射

旧验收入口是 `tests/acceptance/<TC>/` 下的 Go 与 Node 用例；下表把每个旧项落到冻结 AC/TC、可判定的用例或保留的集成证据。`文件::用例` 中的文件均在 `tests/acceptance/` 下，除注明为 `app/`、`cmd/`、`internal/` 的新增单测。

| 旧项 | 冻结判据 | 本仓证据 |
|---|---|---|
| TASK-TC-1 | TASK-AC-1 | `TASK-TC-1/tc1_test.go::TestTASKTC1TheOverviewDeclaresOneItemPerSource`、`::TestTASKTC1EveryItemCarriesItsObservationAndFreshness`、`::TestTASKTC1AggregatesFollowTheDeclaredRules`、`::TestTASKTC1TheRecentEventsAreTheWindowNewestFirst`、`::TestTASKTC1MaintenanceCarriesOriginAndAffectedApplications`、`::TestTASKTC1VisibilityTrimsWhatEachIdentityReads`；页面侧 `TASK-TC-1/overview-page.test.js`、`overview-entry.test.js`；隔离单测 `app/page_readers_test.go::TestRead__DispatchesEachDeclaredItemToItsOwnProjection`、`TestNodesReady__CountsOnlyNodesCarryingAReadyCondition`、`TestAbnormalObjects__FindsUnhealthyObjectsAndTrimsInvisibleApplications`、`TestPendingUpgrades__ReportsEveryUnsettledStateAndSkipsTheSettledOnes`、`TestRecentEvents__KeepsOnlyTheWindowNewestFirstAndTrimsByVisibility`、`TestMaintenanceAffected__ListsNodeLocalApplicationsPerCordonedNode` |
| TASK-TC-2 | TASK-AC-1 | `TASK-TC-2/tc2_test.go::TestTASKTC2TheOverviewOffersNoModificationEntry`、`::TestTASKTC2WriteMethodsAreRefusedOnTheReadInterface`、`::TestTASKTC2TheObjectsAndProjectionStayUnchanged`；页面侧 `TASK-TC-2/overview-readonly.test.js`；声明单测 `app/declaration_test.go::TestOverviewPage__DeclaresSevenItemsEachOnItsOwnSource` |
| TASK-TC-3 | TASK-AC-2 | `TASK-TC-3/tc3_test.go::TestTASKTC3ThePageDeclaresThreeReadsAndSevenEntries`、`::TestTASKTC3TheFourIdentitiesReceiveTheirOwnEntries`、`::TestTASKTC3DirectCallsAreJudgedByTheControlPlane`、`::TestTASKTC3TheFourActionsLeaveDistinctAuditRecords`；页面侧 `TASK-TC-3/applications-page.test.js`；隔离单测 `app/page_readers_test.go::TestRead__DispatchesEachDeclaredItemToItsOwnProjection`、`TestEntryTargets__HidesApplicationsTheSessionMayNotWrite`、`TestEntryTargets__StartsFromTheSpecAndTheProjection`、`TestInstalledApplications__RendersTheObjectFactsAndKeepsAnUninstallingRow`、`app/reading_rules_test.go::TestMayWriteApplication__FollowsTheRoleAndOwnershipRule` |
| TASK-TC-4 | TASK-AC-2 | `TASK-TC-4/tc4_test.go::TestTASKTC4ThePageDeclaresNoUpgradeEntry`、`::TestTASKTC4TheServedPageCarriesNoHigherVersion`、`::TestTASKTC4TheCatalogueStillOffersTheHigherVersion`；页面侧 `TASK-TC-4/applications-no-upgrade.test.js`；声明单测 `app/declaration_test.go::TestApplicationsPage__DeclaresThreeReadsAndSevenEntries` |
| TASK-TC-5 | TASK-AC-2 | `TASK-TC-5/tc5_test.go::TestTASKTC5NoMetricSourceIsUnmeasurable`、`::TestTASKTC5AFailingSourceIsUnmeasurable`、`::TestTASKTC5AConnectedSourceReportsItsSamples`；页面侧 `TASK-TC-5/applications-usage.test.js`；隔离单测 `app/page_readers_test.go::TestApplicationUsage__StatesAnAbsentOrFailingSourceAndReportsSamples` |
| TASK-TC-6 | TASK-AC-2 | `TASK-TC-6/tc6_test.go::TestTASKTC6TheResourceEntryWritesTheApplicationSpec`、`::TestTASKTC6TheUninstallEntryKeepsTheApplicationUntilItIsGone`；页面侧 `TASK-TC-6/applications-entries.test.js`；隔离单测 `app/page_readers_test.go::TestEntryTargets__StartsFromTheSpecAndTheProjection`、`app/reading_rules_test.go::TestTargetOf__StartsFromTheSpecAndTheReconcilerProjection`。卸载预检/取消/确认缺口见[参考](reference.md#已知缺口) |
| TASK-TC-13 | TASK-AC-2 | `TASK-TC-13/tc13_test.go::TestTASKTC13TheReinstallEntrySubmitsTheCurrentSpec`；页面侧 `TASK-TC-13/applications-reinstall.test.js`；隔离单测 `app/reading_rules_test.go::TestActionable__OffersEachActionOnlyInTheStatesTheControlPlaneAccepts` |
| TASK-TC-7 | TASK-AC-3 | `TASK-TC-7/tc7_test.go::TestTASKTC7ThePodPageDeclaresTheProjectionLogAndDelete`、`::TestTASKTC7TheProjectionListsOnlyTheAddressedApplicationsPods`、`::TestTASKTC7ThePerPodLogReadCoversOnlyThatPodsContainers`、`::TestTASKTC7AnOverLimitPerPodLogReadStatesItsWindowBoundAndCut`；页面侧 `TASK-TC-7/pods-page.test.js`；隔离单测 `app/declaration_test.go::TestPodsPage__DeclaresOnlyTheProjectionLogsAndTheSingleDelete`、`app/page_readers_test.go::TestPodProjectionItem__ListsVisibleApplicationsWithTheirProjectionAndStopReason` |
| TASK-TC-8 | TASK-AC-3 | `TASK-TC-8/tc8_test.go::TestTASKTC8DeletingOnePodFromThePageKeepsTheDesiredState`、`::TestTASKTC8ARepeatedDeleteOfTheSamePodHasOneEffect`、`::TestTASKTC8NoPodCreateSpecWriteTerminalOrPortForwardInterfaceExists`；页面侧 `TASK-TC-8/pods-delete.test.js`；隔离单测 `app/page_readers_test.go::TestPodDeleteItem__OffersOnlyAnOwnedAndDeletableApplication`。替代实例由夹具种入，见[参考](reference.md#已知缺口) |
| TASK-TC-9 | TASK-AC-3 | `TASK-TC-9/tc9_test.go::TestTASKTC9TheDeleteEntryFollowsTheApplicationsWriteRole`、`::TestTASKTC9ADirectDeleteWithoutTheWriteRoleIsRefusedAndKeepsThePod`；页面侧 `TASK-TC-9/pods-entries.test.js` |
| TASK-TC-10 | TASK-AC-3 | `TASK-TC-10/tc10_test.go::TestTASKTC10AStoppedApplicationAnswersAnEmptyListWithItsReason`、`::TestTASKTC10AStoppedApplicationOffersNoDeleteEntry`；页面侧 `TASK-TC-10/pods-stopped.test.js`；隔离单测 `app/reading_rules_test.go::TestPodDeletable__RefusesStoppedUninstallingAndDeletingApplications` |
| TASK-TC-11 | TASK-AC-3 | `TASK-TC-11/tc11_test.go::TestTASKTC11AnUnreachableRuntimeIsUnreadableWithAReason`、`::TestTASKTC11ARejectedCredentialIsItsOwnReason`；页面侧 `TASK-TC-11/pods-unreachable.test.js` |
| TASK-TC-12 | TASK-AC-4 | `TASK-TC-12/tc12_test.go::TestTASKTC12TheDetailPageDeclaresTheItemsDashC52Lists`、`::TestTASKTC12EachItemResolvesForTheAddressedApplication`、`::TestTASKTC12TheStaleMarkFollowsTheFreshnessBound`、`::TestTASKTC12AnIdentityThatCannotSeeTheApplicationGetsNoRow`、`::TestTASKTC12LogsAreReadPerApplicationWithinTheBounds`、`::TestTASKTC12AnUnreadableLogSourceStatesTheReason`、`::TestTASKTC12AnInvisibleApplicationReadsNoLogs`、`::TestTASKTC12DisablingTheComponentWithdrawsThePageOnly`；页面侧 `TASK-TC-12/detail-page.test.js`；隔离单测 `app/declaration_test.go::TestDetailPage__DeclaresTheSevenDashC52ItemsAndIsReadOnly` 与 `app/page_readers_test.go::TestDetailHealthItem__RendersEachVisibleApplicationsOwnHealth`、`::TestDetailVolumesItem__KeepsUnresolvedDeclarationsAndResolvedFacts`、`::TestDetailIngressItem__ListsOnlyEndpointsThatTargetTheApplication`、`::TestDetailBackupItem__SelectsCoveringPoliciesAndReportsInvalidSelectors`、`::TestDetailDriftItem__RendersThePolicyAndTheRecordedEntries`、`::TestDetailEventsItem__GroupsTheWindowEventsNewestFirstAndBoundsEachRow`、`::TestDetailLogsItem__NamesThePerApplicationLogRead` |
| TASK-TC-14 | TASK-AC-5 | `TASK-TC-14/tc14_test.go::TestLogReadNarrowedToPod__ReturnsOnlyThatPodsLines`、`::TestUnreadablePodLog__StatesReasonAndKeepsPodFactsReadable`、`::TestIdentityWithoutVisibility__ReadsNoTargetDetail`、`::TestTaskManagerPages__OfferNoApplicationUpgradeEntry`；页面侧 `TASK-TC-14/log-round-trip.test.js` |
| TASK-TC-15 | TASK-AC-6 | **无证据（未实现）**，见[参考](reference.md#已知缺口) |
| KOSD-TC-110 | KOSD-AC-54 | `KOSD-TC-110/tc110_test.go::TestKOSDTC110DisableWithdrawsTheApplicationAndEnableRestoresIt`、`::TestKOSDTC110ThePackageOwnsNothingADisableCouldStop` |
| KOSD-TC-155 | KOSD-AC-72 | `KOSD-TC-155/tc155_test.go::TestKOSDTC155ThePackageInstallsAsOneApplication`、`::TestKOSDTC155TheKernelLoadsThePackedArtifact`、`::TestKOSDTC155TheShellRefusesOnlyTheManifestsPermissions`、`::TestKOSDTC155InstallUninstallReinstall`、`::TestKOSDTC155DigestCoversTheManifestAndEveryAsset`、`::TestKOSDTC155ReadBudgetRejectsTheWholePackage`；页面侧 `KOSD-TC-155/page-shells.test.js`。这里只证明本包自己的装载/撤除/恢复，不是跨产品装卸或文件卷授权 |
| KOSD-TC-168 | KOSD-F-20 | `TASK-TC-8/tc8_test.go::TestTASKTC8NoPodCreateSpecWriteTerminalOrPortForwardInterfaceExists`；页面侧 `TASK-TC-7/pods-page.test.js::the page offers no Pod create, spec write, terminal or port forward control` |
| KOSD-TC-102 | KOSD-F-9 | `KOSD-TC-155/page-shells.test.js::the shell holds no console session material`（浏览器侧不持有会话材料；控制面拒绝属 kosd 契约） |
| KOSD-TC-5 | KOSD-F-16 | **部分证据**：本包自己的贡献撤除——`KOSD-TC-110/tc110_test.go::TestKOSDTC110DisableWithdrawsTheApplicationAndEnableRestoresIt`、`KOSD-TC-155/tc155_test.go::TestKOSDTC155InstallUninstallReinstall` 证明本包的窗口应用与页面在停用/卸载后不存在。冻结判据余下的「未声明贡献拒读且写入被拒绝」「未安装时对象类、设置项、能力都不存在」是扩展宿主证据（`kosd/verification/extensions.md#kosd-tc-5`，P0），本包不声明对象类、设置项或能力，无法提供这些断言；剩余缺口见[参考](reference.md#已知缺口) |

## 迁移与清理记录

- **迁移前检索（合并基 `5944b988`）**：`git ls-files '*.sh'` 为空；`git grep -n '^| *TC'` 未命中 Markdown TC 表行；旧验收入口只有 `tests/acceptance/<TC>/` 的 Go/Node 用例，`git grep -n 'tests/acceptance'` 命中 Makefile、README、`tests/shell/api.test.js` 与用例内部装配引用。
- **替代关系**：可隔离的页面声明与读取规则已迁到 `app/`、`cmd/package`、`internal/artifact` 的原生单测（`dynamicfake` 假客户端，无网络、无服务、无集群）；只能经控制面、页面壳与打包路径验证的性质保留在 `tests/acceptance/` 作为独立集成证据，由 `make integration` 在 CI 运行。
- **清理结果**：`make acceptance` 目标与 README 中对应命令已移除，改由 `make integration`；`tests/acceptance/` 保留为具名运行验收，不按 `*.sh` 批量删除，未发现需要删除的产品/安装/运维/构建脚本。迁移后 `git grep -n 'make acceptance'` 为空；`git grep -n 'tests/acceptance'` 仅剩 Makefile 的测试目标、README 与验收用例自身的夹具引用。
