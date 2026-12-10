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
| `assets/pages/` | 四个页面壳；概览与应用页按控制面投影逐项渲染（`TASK-C-1`、`TASK-C-2`），详情与 Pod 页待接入 |
| `tests/acceptance/fixtures/` | 装配：把本仓打出的包装进一次性集群对象集、审计桩、账号会话与控制面读写接口，供用例读取页面并提交动作 |
| `tests/acceptance/TASK-TC-1/` | 概览逐项读取：来源类型、观测时间、聚合规则、事件窗口与顺序、维护归属、四种身份的可见性 |
| `tests/acceptance/TASK-TC-2/` | 概览只读：写方法被拒、页面无修改入口、请求前后对象与投影不变 |
| `tests/acceptance/TASK-TC-3/` | 应用页逐项读取与四种身份：入口目标按角色与所有权出现，直接调用被拒，结果从应用对象读出（`KOSD-C-59`、`KOSD-AC-16`、`KOSD-AC-61`） |
| `tests/acceptance/TASK-TC-4/` | 无升级与更新提示入口：目录发布更高版本后应用页仍不出现升级入口或目标版本（`APPSTORE-C-79`、`APPSTORE-C-80`） |
| `tests/acceptance/TASK-TC-5/` | 指标源未接入：资源占用不可测量并给出原因，其余条目照常可读，不呈现零用量 |
| `tests/acceptance/TASK-TC-6/` | 资源规格与卸载入口：上限写入后可读值等于应用 spec，卸载期间保持可见、对象消失后从列表移除 |
| `tests/acceptance/TASK-TC-12/` | 应用详情页：逐项来源与观测时间、陈旧标记、按应用的日志读取边界与截断、不可见身份无行与读不到日志、停用后页面与入口一起消失且他组件页面不受影响（`DASH-C-52`、`KOSD-C-64`、`KOSD-C-59`、`KOSD-AC-54`） |
| `tests/acceptance/KOSD-TC-*/` | 装载、卸载、停用与打包契约的验收用例 |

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

## 迁移映射与待跟踪项

覆盖率门禁由 `make coverage` 判定，它只统计单测，并按原始计数逐文件打印分子与分母。新增的测试按承载的实际行为命名，用 `文件::测试名` 标识；目录名（如 `TASK-TC-*`、`KOSD-TC-*`）只是迁移来源，不替代测试名。设计编号保留在测试体内的注释与下表的追溯列中。

### 单测与集成分开统计（口径）

- Go 语句覆盖率：`make coverage` 的 Go 段只跑 `./app ./internal/... ./cmd/package`（纯单测，用动态假客户端 `dynamicfake`，不起集群、不发 HTTP），判定与打印都用原始语句计数。集成/验收用例在 `./tests/...`，由 `make test` 与 `make acceptance` 单独执行，**不计入覆盖率分母**。这样「单测覆盖率」与「含集成的总体覆盖率」不再混为一个数字。
- Node 行覆盖率：只统计窗口运行时加载的生产资产，分母由覆盖率检查器**递归遍历** `assets/` 得到（与打包枚举同一集合，不是写死的清单），测试源码与 fixture 排除在外；新增 `.js` 资产会进入分母，若测试运行从未加载它则直接失败，不会静默漏出分母。

### 新增/迁移测试与设计判据的对应

| 设计判据 | 覆盖该判据的测试（`文件::测试名`） |
|---|---|
| `KOSD-AC-54`（扩展停用后页面与入口消失、对象与数据仍在，重新启用恢复） | `tests/acceptance/TASK-TC-12/detail-page.test.js::disabling the component withdraws the detail page and its entry while another surface stays`、`tests/acceptance/KOSD-TC-110/tc110_test.go::TestKOSDTC110DisableWithdrawsTheApplicationAndEnableRestoresIt`、`tests/acceptance/KOSD-TC-110/tc110_test.go::TestKOSDTC110ThePackageOwnsNothingADisableCouldStop`；Go 纯单测：`app/page_readers_test.go::TestVisibleApplications__hidesObjectsTheRuleCannotSee` |
| `KOSD-AC-72`（系统应用作为扩展可单独装载/卸载；filemanager 对未授权卷与他人卷的访问被拒绝） | 本仓装卸证据（既有用例，保留）：`tests/acceptance/KOSD-TC-155/tc155_test.go::TestKOSDTC155InstallUninstallReinstall` 覆盖系统应用扩展的单装/卸载/重装；**这不等于** `kosd`/`kos-filemanager` 的跨包装卸或授权卷边界验收（filemanager 对未授权卷与他人卷的访问被拒绝），那部分归 `kosd/verification/extensions.md`（`KOSD-TC-155/156/157 → KOSD-AC-72`），本包不重复实现，也不在本 PR 临时发明契约。上表把 Pod 身份/不可见目标错误归到本判据，已更正为 `TASK-AC-3`/`TASK-AC-4`。 |
| `TASK-AC-1`（概览页每项带来源类型与来源、只读、聚合项按 `KOSD-C-53` 判定；`TASK-TC-1/2`） | 集成验收（既有用例，保留）：`tests/acceptance/TASK-TC-1/overview-page.test.js`、`tests/acceptance/TASK-TC-1/tc1_test.go`、`tests/acceptance/TASK-TC-2/overview-readonly.test.js`、`tests/acceptance/TASK-TC-2/tc2_test.go`。本轮未改写为纯单测，故无 `文件::测试名` 形式的纯单测条目。 |
| `TASK-AC-2`（应用页动作入口按角色与所有权出现、无写权限被拒、重装/卸载投影；`TASK-TC-3/4/5/6/13`） | 集成验收（既有用例，保留）：`tests/acceptance/TASK-TC-3/`、`TASK-TC-4/`、`TASK-TC-5/`、`TASK-TC-6/`、`TASK-TC-13/` 目录下的 `*_test.go` 与 `*.test.js`。Go 纯单测（本轮新增的动作路由与状态门禁）：`app/page_readers_test.go::TestValueRoutesEveryDeclaredItem__sendsEachDeclaredIdToItsOwnHandler`、`app/reading_rules_test.go::TestActionable__followsApplicationState`。 |
| `TASK-AC-3` / `KOSD-C-59`（Pod 删除入口只对可写身份出现；Guest 与不可见应用拿不到目标） | Go 纯单测：`app/page_readers_test.go::TestPodDeleteItem__offersNoTargetForGuest`、`app/page_readers_test.go::TestPodDeleteItem__offersOwnedApplicationToMember`、`app/reading_rules_test.go::TestPodDeletable__refusesStoppedAndUninstallingApplication` |
| `TASK-AC-4` / `KOSD-C-59`（看不到该应用的身份连详情页与入口都看不到，不泄露他人事实） | `tests/acceptance/TASK-TC-12/detail-page.test.js::an identity that cannot see the addressed application gets neither the page nor its entry`、`tests/acceptance/TASK-TC-14/log-round-trip.test.js::an identity without the application's row reads none of its detail`；Go 纯单测：`app/page_readers_test.go::TestDetailIngressItem__keepsForeignEndpointOffRow`、`app/reading_rules_test.go::TestDetailIngressOf__carriesOwnFacts` |
| `TASK-AC-5`（从可见应用定位 Pod 日志；`TASK-TC-7`） | 集成验收（既有用例，保留）：`tests/acceptance/TASK-TC-7/tc7_test.go::TestTASKTC7ThePerPodLogReadCoversOnlyThatPodsContainers`、`tests/acceptance/TASK-TC-7/pods-page.test.js::the window reads only the addressed application's Pod projection`。Go 纯单测：`app/page_readers_test.go::TestPodLogsItem__statesReadAtReadTimeRule`。 |
| `TASK-AC-6` / `KOSD-C-76`（Pod 实际运行身份：显式账号 vs 默认、未知不默认补、无权不出现凭据） | 本轮纯单测只覆盖 Pod 投影与删除入口的权限/状态判据（见 `TASK-AC-3` 行）；**身份三段仍待补**，见下方「未覆盖」段。 |

### 本轮迁移未覆盖、需另行跟踪的设计项

- **`TASK-TC-6` 卸载的预检/取消/确认契约（`KOSD-C-122`）**：现有测试只覆盖直接 `DELETE`（`If-Match` 前置条件）与预置「卸载中」状态（`tests/acceptance/TASK-TC-6/applications-entries.test.js::the uninstall entry deletes behind If-Match and keeps the row visible`），未覆盖预检、取消无副作用与确认三段。跟踪条目引 `KOSD-C-122` 与 `kos-taskmanager/03-acceptance.md#task-tc-6`。
- **`TASK-TC-15`（P1，`TASK-AC-6`）的实际身份三段**：`tests/acceptance/TASK-TC-14/log-round-trip.test.js` 与 `tests/acceptance/TASK-TC-12/detail-page.test.js` 只断言页面、Pod 行或读取入口对无权身份不可见；**这不证明**实际运行账号、命名空间或凭据层面的拒绝。「未知时不默认补为 `default`」与「显式指定账号 vs 实际默认账号」两段仍待补。跟踪条目引 `TASK-AC-6` 与 `TASK-TC-15`，记 P1，不降级。
- **`KOSD-AC-72` 系统应用装载与授权卷边界**：属 `kosd`/`kos-filemanager`，`kosd/verification/extensions.md` 已把 `KOSD-TC-155/156/157 → KOSD-AC-72` 归到该处；本包不重复实现，也不在本 PR 临时发明契约。

### 验收入口清理（`tests/acceptance/` 路径数）

本分支未删除任何受跟踪的 `*.sh` 旧入口。`tests/acceptance/` 下受跟踪路径由合并基 `5944b988` 的 **44** 个变为 **45** 个：仅新增 `tests/acceptance/TASK-TC-1/pending-requested_test.go`，无删除（`git ls-tree -r --name-only <sha> -- tests/acceptance/ | wc -l`）。`make acceptance` 与 README 的引用保留；`tests/acceptance/` 里的集成用例仍有价值，纳入 `make test`，不并入覆盖率分母。

## 构建与运行

```sh
make lint        # gofmt 检查、go vet、ES 模块语法检查
make test        # Go 单元与验收用例，以及 Node 页面壳用例
make coverage    # 只对单测重跑并计覆盖率：Go 生产语句覆盖率与 Node 页面资产行覆盖率低于 80% 时失败
make integration # 单独跑 tests/acceptance/ 的验收用例（覆盖率门禁不再执行它们，此处补上）
make acceptance  # 只跑 tests/acceptance/，-v
```

本地查看页面壳：把仓库根目录用静态文件服务打开 `assets/index.html`。未带控制台来源时窗口按独立预览运行，只渲染页壳与路由，不读取任何数据。

`make coverage` 是 CI 里的覆盖率检查（Build and test job 的一步），只统计单测：Go 只跑本仓库的单测包（`./app ./internal/... ./cmd/package`，用例里的集成用例不计入），Node 只统计窗口加载的生产资产、并把测试用例排除在分母之外。它按原始计数判定并逐文件打印分子与分母，Node 的分母由检查器递归遍历 `assets/` 得到，若某个生产资产在测试运行中从未被加载则直接失败。验收用例由 `make integration` 单独执行，不计入覆盖率。它是 CI 检查，不是 GitHub 的必需状态检查（`required_status_checks` 未配置）；分支合并门禁以仓库设置为准。

## 依赖

- kos-sdk：清单结构、打包与安装路径检查（`SDK-C-1`、`SDK-C-3`、`SDK-C-4`）。
- kos-dashboard：窗口与页面宿主；验收用例经它的应用注册表与资产存储判断装载、卸载与停用后的可见性。
- kosd：控制面 API、Pod 投影与动作（`KOSD-C-12`、`KOSD-C-76`、`KOSD-C-77`）。
