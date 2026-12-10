# 服务端不变量与属性测试

这份文档对应 `server/` 下的五类测试文件（2026-12，基于 6b565c2）：

| 文件 | 内容 |
|---|---|
| `known_counterexamples_test.go` | 已确认的反例。每个测试断言「问题现在仍然能复现」，所以 `go test` 是绿的；修好之后它会失败，提醒删掉该测试并放开对应限制。`go test -v` 会打印 `KNOWN-COUNTEREXAMPLE Cn: 最小输入` |
| `prop_records_test.go` `prop_people_test.go` `prop_misc_test.go` | 基于 pgregory.net/rapid 的属性测试和状态机（模型对照） |
| `exhaustive_test.go` | 小状态空间的穷举，每个测试的注释写明了边界 |
| `fuzz_test.go` | Go 原生模糊测试，平时只跑种子 |
| `prop_helpers_test.go` | 不开端口的测试服务器（临时目录 + SQLite + `ServeHTTP`） |

所有测试只用 `t.TempDir()`，不碰真实数据目录。非测试代码只改了下面「已修复」一节列出的几处，没有改表结构。

**重新发现一个反例**：属性测试的生成器避开了已知反例的输入。放开限制即可看到 rapid 给出的最小例子：

```sh
HEALTHFOLIO_UNRESTRICTED=C2 go test ./server -run TestPropRecordsMatchModel   # 可用 C1、C2、C11 或 all
```

**跑模糊测试**：`go test ./server -run '^$' -fuzz FuzzParseBody -fuzztime 30s`（另有 `FuzzReportBody`、`FuzzMCP`、`FuzzCleanName`）。

**加大力度**：`go test ./server -run TestProp -rapid.checks=500 -rapid.steps=60`。

**模糊测试结果**（2026-12-10，Mac mini，每个目标 30 秒）：`FuzzParseBody` 15 万次、`FuzzCleanName` 13.7 万次、`FuzzMCP` 12.5 万次、`FuzzReportBody` 4.8 万次，都没有崩溃或违反断言，所以 `testdata/fuzz/` 里没有新增种子。

**依赖**：`go.mod` 新增 `pgregory.net/rapid v1.3.0`（只在测试里用）。`go mod tidy` 顺带把 `github.com/klippa-app/go-pdfium` 从 indirect 挪到了 direct（`pages.go` 本来就直接引用它）。

---

## (a) 历史修复 → 属性 / 测试

编号沿用调研报告 A 表。「UI」表示只涉及界面，按约定不测。

| # | 修复 | 测试 | 说明 |
|---|---|---|---|
| 1 | 报告重发留下旧条目 | `TestPropReportsMatchModel` | 任意重发序列后，条目 = 最后一次的条目（数量和顺序） |
| 2 | 同名条目互相覆盖 | `TestPropReportsMatchModel` | 生成器会产生同名条目 |
| 3 | 旧库保留 UNIQUE 规则 | 部分：`TestPropReportsMatchModel`（重启后迁移再跑一遍，数据不变） | 没有构造 0.0.12 旧库；仓库原有测试覆盖旧库迁移 |
| 4 | 数据目录搬家后找不到原件 | `TestExhaustiveMovedReportFolder` | 末级目录名穷举到 3 个字符 × POSIX / Windows 前缀 |
| 5 | 只凭回环地址就跳过密码 | `TestExhaustiveThisComputer`、`TestExhaustiveDashboardOnlyForThisComputer` | 15 个对端 × 64 种代理头组合 × 26 个 Host |
| 6 | 每次保存设置泄漏一个连接 | 未覆盖 | 需要 desktop 层的启动 / 停止循环 |
| 7 | 托盘菜单无锁读 | UI（竞态） | |
| 8 | /report 保留点开头的文件名 | `TestExhaustiveReportFileNames`、`FuzzReportBody` | 文件名穷举到 3 个字符 + 攻击名 |
| 9 | writeFileAtomic 留下临时文件 | `TestPropWriteFileAtomic`、`TestPropReportsMatchModel`（无 `.tmp-*`） | rename 失败的分支没法在不改代码的情况下触发 |
| 10 | 带 zone / IPv4 映射地址被当成非本地 | `TestExhaustiveLANAddresses` | 9 个网段的边界 ±1，三种写法，外加随机地址 |
| 11 | 弹窗显示失败被当成拒绝 | `TestPopupThatWasNotAnsweredChangesNothing`、`TestExhaustivePairingRequests` | 弹窗只在 macOS 有，其他系统跳过第一个 |
| 12 | 拒绝没有 reason | `TestPairingRefusalsHaveAReason` | 固定集合：bad_request、wrong_code、needs_code、unknown_request、rate_limited、denied、expired。没有检查「每次拒绝都写进历史」 |
| 13 | 同一手机重新配对多出一个设备 | `TestPropPeopleAndPhones` | 每个 device_id 一行；旧 token 401，新 token 200 |
| 14 | AI token 能写 | `TestRouteTokenMatrix` | 15 个写接口 × 3 种 AI token，全部非 2xx，且数据未变 |
| 15 | 仪表盘对整个局域网开放 | `TestRouteTokenMatrix`、`TestExhaustiveDashboardOnlyForThisComputer` | 共享 token 只给本机 |
| 16 | 图表按到达日统计 | `TestPropRecordsMatchModel` | `Activity[d].Records` = 当天采样的有效记录数 |
| 17 | 一次同步多批产生多行历史 | `TestPropHistoryMergeConservesTotals`、`TestPropRecordsMatchModel` | 行数和三个合计都对照模型 |
| 18 | 入库失败仍回 OK | `TestReportThatCannotBeStoredIsAnError` | 用删表模拟失败 |
| 19 | tailscale 命令慢拖慢回复 | 未覆盖 | 需要可注入的查询函数（接缝） |
| 20、27、28、33、38、40、42 | 动画 / 布局 / 翻译 / pdf.js | UI | |
| 21 | `dropped: null` | `TestListsAreNeverNull` | 另见反例 C28（非同步历史行的 `types`） |
| 22 | 多余索引 | `TestNoRedundantIndex` | WAL 大小没测 |
| 23 | Close 不等后台 VACUUM | `TestOpenCloseRightAway` | |
| 24 | mcp-remote 参数带空格 | `TestPropMCPConnect` | 任意名字 / token：每段 JSON 可解析且含 token 和地址 |
| 25 | 数据目录 0755、库 0644 | `TestDataFolderIsPrivate` | 仅 Unix |
| 26 | 仪表盘密码不限次数 | `TestExhaustivePasswordLimiter` | 没有时钟接缝，测试直接改限流表里的时间 |
| 29 | query_sql 能读 devices / prefs | `TestExhaustiveSQLPolicy`、`TestRouteTokenMatrix`、`TestQuerySQL*`（原反例 C3a–c 已修复） | 现在是允许名单 |
| 30 | AI 查询可能跑不完 | 未覆盖 | `queryTimeout` 是 15 秒常量，测一次要 15 秒；需要接缝 |
| 31 | 设备名伪造对话框文字 | `TestPropCleanName`、`TestPropPairedNamesAreClean`、`FuzzCleanName`、`TestCleanNameInvisibleCharacters`（原反例 C31 已修复） | 现在按 Unicode 类别判断 |
| 32 | 缺 CSP / nosniff，HEAD 失败 | `TestDashboardHeaders` | `go test` 下没有构建好的网页，测的是兜底页 |
| 34 | 没有空闲超时 / 头部上限 | 未覆盖 | 配置值，仓库原有测试 |
| 35 | Bonjour 广播残留 | UI（系统进程） | |
| 36 | 统计每 5 秒重数 84 万行 | `TestPropRecordsMatchModel` | 每一步之后 `/stats` = 重新计数 |
| 37 | 旧版 App 总是拿到主人和家庭权限 | `TestExhaustivePairPerson` | 126 种情况的判定表 |
| 39 | build-web.sh | 不适用 | |
| 41 | CLI 读错数据目录 | 未覆盖 | 在 `cmd/`，要起子进程 |

---

## (b) 不变量 → 状态

「成立（边界内）」= 穷举通过；「属性通过」= rapid 随机检验通过（默认次数，另用 300–400 次手动跑过）。

### 已修复（见 CHANGELOG 的 Unreleased）

这一轮找到的问题里，下面六个已经修掉，对应的反例测试改成了正式测试。没有改表结构。

| 原编号 | 问题 | 修法 | 现在的测试 |
|---|---|---|---|
| C3b | `SELECT hex(data) FROM sqlite_dbpage` 读到数据库文件的原始页（设备名、token 哈希、IP、prefs、家人名字） | `sqlPolicy` 从「按表名拒绝」改成「只允许读名单里的」：`records`、`checkup`、`reports`、`sync_log`、视图 `daily` 和 `v_*`、`sqlite_master`（只有表定义）、`json_each` / `json_tree`、允许的 pragma 函数。其余一律拒绝 | `TestQuerySQLNeverShowsHiddenValues`：近 80 种绕过写法 × 4 种 token × 3 个 person 参数，回复里不能出现 10 个金丝雀值的 7 种编码；`TestExhaustiveSQLPolicy`（2,942,160 次调用） |
| C3c | `sqlite_sequence`、`dbstat`、`pragma_index_info('devices_device_id')` 泄漏行数和大小 | 同上；pragma 只能描述名单里的表和它们的索引 | 同上 |
| C3a | 只给一个人的 AI token 能读全家的 `sync_log` | 这类 token 查询时，连接上临时建两层视图，`sync_log` 只剩自己那个人的行；直接读 `main.sync_log` 被拒。中间那层视图名每次查询随机生成，防止用同名 CTE 冒充 | `TestQuerySQLHistoryOfOnePerson`：19 种写法都读不到别人的行；能看全家的 token 行为不变；并发混跑后连接上不留临时视图 |

| C7c | 吊销一台有家庭权限的手机后，它用同一个 device_id 再配对，家庭权限自动回来 | `pairPerson`：被吊销过的手机再配对时保留原来的人，但不保留家庭权限，带主人的 person_id 也不给；只有「主人还没人认领、也没有别的手机」时才给（和第一台手机一样）。之后由主人在仪表盘打开「可以管理家庭」 | `TestRevokedPhonePairsAgainWithoutFamilyRights`；`TestExhaustivePairPerson` 加了两种被吊销的手机（126 种情况）；`docs/people-api.md` 加了一段 |
| C16 | 设置备份里 `{"api_key":["sk-…"],"password":12345,"token":{"value":"…"}}` 这类不是字符串的密钥被写进磁盘，并经 MCP `get_app_settings` 给到 AI | `dropSecrets`：名字像密钥就丢，不看值的类型（数组、数字、对象、布尔、嵌套都一样）。唯一例外：名字带 `tokens`、不带别的密钥词、值是数字或布尔的（如 `maxTokens: 4096`），这是 token 数量而不是密钥，保留 | `TestSettingsBackupDropsSecretsOfAnyType`（文件、HTTP、MCP 三处都查）；`TestPropDropSecrets`：任意嵌套 JSON，结果 = 测试自己算的「去掉密钥后的文档」 |
| C31 | 设备名 / 人名里的 U+061C、U+00AD、U+2060–2064、U+206A–206F、U+180E、U+034F、U+115F、U+3164、U+FFF9、标签字符等不可见 / 方向字符留在「允许？」对话框里 | `cleanName`：去掉全部控制字符（Cc）和格式字符（Cf），外加几个「算字母但不显示」的字符（U+034F、U+115F、U+1160、U+17B4、U+17B5、U+3164、U+FFA0、U+2800）。仍然幂等 | `TestCleanNameInvisibleCharacters`（30 个字符 + 18 个各语言的正常名字）；`TestPropCleanName`、`FuzzCleanName` 改成检查整个 Cf 类别 |

对合法查询的影响：只给一个人的 token 写 `main.sync_log`（带库名）会被拒，写 `sync_log` 正常；`pragma_table_list` 里会多出两个临时视图名。其余文档里承诺的查询都在 `TestQuerySQLLegitimateQueries` 里（27 条 × 4 种 token）。

`cleanName` 对名字的取舍：

- 中日韩文字、阿拉伯文、希伯来文、天城文、泰文、组合重音都不变。
- 零宽连接符（U+200D）只在两个 emoji 之间保留，所以 👨‍👩‍👧‍👦、👩🏽‍⚕️、🏳️‍🌈 仍然是一个图；其他位置的去掉（修复前是全部去掉，家庭 emoji 会散成几个人）。代价：波斯文和印度系文字里少数靠它改变连写形状的地方，形状会变，意思不变。
- 变体选择符（U+FE00–FE0F、蒙古文的 U+180B–180D）保留：emoji 的彩色形式和汉字异体靠它。它们不显示、也不改变方向。
- 英格兰 / 苏格兰 / 威尔士旗是用标签字符拼的，去掉后显示成一面黑旗 🏴。

被吊销手机的取舍：主人吊销了**自己唯一的**手机再配对时，这台手机仍然是主人，但 `family` 是 false，要在仪表盘里打开一次开关。这是有意的：服务器分不清「主人自己重新配对」和「被吊销的那台手机又回来了」。

### 已确认的反例

每条都由 `TestKnownCounterexample_Cn…` 实际跑出来。「改动影响」指修复是否会改变用户读到的 SQL 结构或同步行为。

另有 6 条还没修的条目（S1–S6）不在这个仓库里描述，也没有测试；修好后再补进「已修复」。

| 编号 | 最小复现 | 责任代码 | 用户看到的后果 | 建议修法 / 影响 |
|---|---|---|---|---|
| **C1a** 高（丢数据） | 发 `{uuid:U1, BodyMass…70}`；删 U1；再发 `{uuid:U2, 内容相同}` | `store.go:54` 内容唯一键 + `:364` INSERT OR IGNORE + `:379` | 用户删掉一条体重后重新录入同样的值，服务器回 added=0，这条数据永远不出现 | 有 uuid 的记录以 uuid 为准，内容唯一键只用于无 uuid 的行。**会改变去重行为和 records 的唯一约束**（需要迁移） |
| **C1b** 高 | 一批里两条 uuid 不同、内容相同的记录 | `store.go:54` | 只存一条；删第二条无效，删第一条则两条都没了 | 同 C1a |
| **C2** 中 | 先到 `{uuid:V, deleted:true}`，后到 V 本身（同一批或分两次） | `store.go:385-400` 删除只是 UPDATE 已有行 | 手机上已删除的数据在服务器上一直有效 | 记录「已删除的 uuid」（墓碑表），插入时检查。加一张内部表，不影响用户读的表 |
| **C4** 中 | 加 A；A 同步一次；删 A；加 B → B 的历史里是 A 的同步 | `store.go:78` people.id 无 AUTOINCREMENT；`people.go:812` 保留 sync_log | 新家人的同步历史和图表显示别人的记录 | people.id 加 AUTOINCREMENT，或删人时清掉其历史行。前者要迁移表，不影响同步 |
| **C8a** 中 | A、B 各有报告在同名文件夹 F，A 的存储路径已过期（数据目录搬过）；A 并入 B | `people.go:856-867, 952`、`store.go:577` | A 的报告显示的是 B 的原件 | 合并时按解析后的路径更新 folder。不影响结构 |
| **C8b** 低 | A、B 有同一个报告 id；A 并入 B | `people.go:855-868, 941-943` | A 的文件夹留在磁盘上没人引用 | 合并后删除或并入孤儿文件夹 |
| **C8c** 中 | B 有无 uuid 的记录，A 有同内容带 uuid 且已删除的记录；A 并入 B | `people.go:940` INSERT OR IGNORE | 合并后记录有效且没有 uuid，之后的删除找不到它 | 合并走 InsertRecords 的同一套规则 |
| **C9a** 中 | 报告 R 先带 a.pdf，重发带 b.pdf | `server.go:686-710` 只增不删 | 文件夹和备份里两个文件都在 | 重发时删掉不在新版本里的文件。影响备份内容 |
| **C9b** 中 | 文件夹名 F 被占用；`abcdefgh-2` 和 `abcdefgh-3` 都要 F | `server.go:666-674`（后缀取 id 前 8 位） | 两份报告共用一个文件夹，读其中一份得到另一份的 report.json | 后缀用完整 id 或递增数字 |
| **C9c** 低 | 无 id 的报告占了文件夹 G；带 id 的报告也要 G | `server.go:666` | report.json 被覆盖，两行共用一个文件夹 | 同 C9b |
| **C9d** 低 | `items: []` 且带一个文件的报告 | `store.go:964` | 磁盘和备份里有，仪表盘列表里没有，人数统计两处不一致 | 列表以 reports 表为准 |
| **C11** 中 | `{"value":72.0}`（存成 "72"），再发管道格式 `…\|72.0\|…` | `parse.go:211`、`store.go:54` | 同一条数据两行，合计翻倍 | 入库前统一数字写法。**影响去重**，旧数据需要一次清理 |
| **C12** 中 | 同一时刻分别写成 `…T00:00:00Z` 和 `…T08:00:00+08:00` | `store.go:54, 172`、`mcp.go:479` | 两行；按天汇总和排序按文本算 | 入库时规范化时间。**会改变 start/end 的文本**，属于用户可见变化，需谨慎 |
| **C13** 中 | 3 个字段的管道行；`[{"start":"S"}, {"uuid":"U","deleted":1}, 7]`；CSV 里 type 为空的行 | `parse.go:77, 154-169, 198, 247` | 坏行被悄悄丢弃且不计入 received；`deleted: 1` 被忽略；type 为空的行入库 | 计入 received 并报告 rejected；拒绝空 type。改变 /ingest 的回复字段 |
| **C14** 低 | `Record{Value:"a\|b"}` 经 `Pipe()` 再解析 | `parse.go:38, 76-80`、`outputs.go:99` | hook 收件箱里的行读回来字段错位 | 管道格式转义，或 hook 改用 JSON Lines |
| **C17a** 低 | 聊天 id `a/b` 和它哈希后的文件名同名的另一个 id；以及 `A` 与 `a` | `backup.go:40-50` | 后者覆盖前者；macOS / Windows 上大小写不同的 id 是同一个文件 | 一律哈希 |
| **C17b** 低 | id 为 `" x "` 的聊天 | `backup.go:158, 210, 226` | 列表里有，按列表里的 id 取是 404 | 存和取用同一套规范化 |
| **C28** 低 | 任何非同步的历史行 | `store.go:654, 756` | `/api/logs` 里 `"types": null` | 写入时存 `[]` |
| **C29** 低 | 同一批重发 | `outputs.go:25-57`、`server.go:565` | 当天 CSV 里有两行，回复里 `csv: 1` | 只写新增的记录。影响 CSV / hook 输出 |
| **C37** 低 | 手机存了设置；主人在仪表盘把它移到另一个人名下 | `backup.go:339-345, 387` | 该手机取设置得到 404（或那个人另一台手机的设置） | 移动设备时带上它的设置文件 |

### 成立的不变量

| 不变量 | 状态 | 测试 / 边界 |
|---|---|---|
| I1、I2、I11、I13（限制内）：记录库 = 模型 | 属性通过 | `TestPropRecordsMatchModel`：6 条样本、JSON Lines / 数组 / 对象 / CSV / TSV / 管道、任意分批和重发；避开 C1、C2、C11 |
| I13、I14（普通文本）：各格式解析结果一致，Pipe 可逆 | 属性通过 | `TestPropParseBodyFormatsAgree`、`TestPropParseBodyJSONRows`、`FuzzParseBody` |
| I5、I36、I8（记录部分）、I22 | 属性通过 | `TestPropPeopleAndPhones`：3 台手机 × 3 个人，配对 / 吊销 / 删设备 / 移设备 / 加人 / 删人 / 合并；400 次 × 60 步无反例 |
| I7（判定表本身） | 成立（边界内） | `TestExhaustivePairPerson`：126 种情况与 `docs/people-api.md` 一致 |
| I18 路径不越界 | 成立（边界内）+ 属性通过 | `TestExhaustiveNames`（≤5 个字符，111,111 个 id）、`TestExhaustiveReportFileNames`、`TestPropNamesStayInsideTheirFolder`、`FuzzReportBody` |
| I19 配对请求状态机 | 成立（边界内） | `TestExhaustivePairingRequests`：一台手机、7 种事件、长度 ≤6 的全部 137,256 个序列，时钟注入 |
| I20 配对码 | 成立（边界内，单进程） | `TestExhaustivePairingCode`：≤8 次猜测的全部 510 个序列 × 是否过期 |
| I21、I22、fix 14、15 | 通过 | `TestRouteTokenMatrix`：9 种 token × 全部路由，金丝雀值；`TestExhaustiveCanAccess`（48 种） |
| I3 query_sql 只读名单里的表，一个人的 token 只读自己的历史 | 成立（边界内）+ 通过 | `TestExhaustiveSQLPolicy`：41 个动作码 × 138 × 26 × 4 个库名 × 5 种调用者 = 2,942,160 次调用；`TestQuerySQL*` |
| I6 的可测部分、fix 5 | 成立（边界内） | `TestExhaustiveThisComputer`：24,960 个请求 |
| I30、fix 10 | 成立（边界内） | `TestExhaustiveLANAddresses` |
| I10（限流表的判定）、fix 26 | 成立（边界内） | `TestExhaustivePasswordLimiter` |
| I9、I24（限制内）：报告 = 模型，重启后不变 | 属性通过 | `TestPropReportsMatchModel`；避开 C9a–d |
| I26 统计缓存 | 属性通过 | `TestPropRecordsMatchModel` 每步检查 |
| I27 历史合并守恒 | 属性通过 | `TestPropHistoryMergeConservesTotals` |
| I16（任何类型的值） | 属性通过 | `TestPropDropSecrets`：任意嵌套深度 |
| I31（全部 Cc、Cf 和不显示的字母）、幂等 | 属性通过 | `TestPropCleanName`、`FuzzCleanName` |
| I35 | 通过 | `TestPropWriteFileAtomic`：8 个并发写 + 1 个读 |
| I39 | 成立（边界内） | `TestExhaustiveMovedReportFolder` |

顺带记下的两个行为（不算反例）：

- `Host: 127.0.0.1:8787.evil.com` 和 `localhost:evil.com` 被当成本机（只看最后一个冒号之前的部分）。浏览器不会发端口不是数字的 Host，所以网页利用不了；穷举表里明确列出，行为变了测试会报。
- AI token 不只能用于 `/mcp`：它也能通过 HTTP 读 `/stats`、`/auth`、`/people`、`/backup/reports*`（只限它能看的人，金丝雀检查通过）；聊天和设置只能走 MCP；所有写接口都被拒。
- `DELETE /api/devices/{id}` 对没吊销的设备回 `200 {"ok":true}` 但什么也不做（只删已吊销的）。

---

## (c) 没有覆盖的

| 项 | 原因 |
|---|---|
| 所有 UI 行（7、20、27、28、33、35、38、40、42） | 约定：界面不写单元测试 |
| I6 转发器（rootless Docker、`ssh -L`、不加头的反向代理） | 回环对端 + 无代理头时服务器无从分辨，测试里造不出区别；只能靠部署文档 |
| I4 / I5 / I7（旧 `/pair`）的并发竞态、I20 两个进程同时写配对码文件 | 需要可控的调度或多进程；本轮只测了顺序行为 |
| fix 6 连接泄漏、fix 41 数据目录解析、I40 版本逻辑、自动更新 | 在 `desktop/`、`cmd/` 或发布流程里，不在 `server` 包的测试范围 |
| fix 19 Tailscale 查询、fix 30 查询超时 | 需要接缝：可注入的查询函数；`queryTimeout` 改成可配置 |
| I23 主人归属的可用性、I25 restoreReportItems、I32 AppleScript 转义、I33 交接码、I34 Origin 检查、I38 fileHashes、I12 的排序部分、I15、I29 的 hook 部分 | 本轮没写；I33 和 I25 值得下一轮补 |
| 旧版数据库（0.0.3–0.0.19）的真实样本迁移 | 只测了「同一版本重启后不变」 |
| Bonjour、原生对话框的真实显示 | 系统行为 |

**需要接缝才能测得更干净的地方**（本轮按约定没有加）：

1. `failures`（密码限流）没有时钟：`TestExhaustivePasswordLimiter` 直接改内部表的时间。
2. 配对码的过期用 `time.Now`：`TestExhaustivePairingCode` 直接写一份已过期的码文件。
3. `statsMaxAge`、`queryTimeout` 是常量。
4. `TailscaleAddr` 直接执行命令。
5. `writeFileAtomic` 的 rename 失败分支。
