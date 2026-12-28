# DocNum Hub API 接口说明

- Base URL：`/api/v1`；格式：`application/json`（下载接口返回 `application/vnd.openxmlformats-officedocument.spreadsheetml.sheet`）。
- 鉴权：除登录、健康检查、版本号外均需请求头 `Authorization: Bearer <token>`。
- 统一错误结构：

```json
{ "error": { "code": "APPLICATION_STATE_CONFLICT", "message": "申请状态已变更，请刷新" }, "request_id": "..." }
```

- 分页结构：`{ "items": [...], "page": 1, "page_size": 20, "total": 123 }`（`page_size` 上限 100）。

## 1. 公开与认证接口

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET | `/healthz`、`/readyz` | 公开 | 存活 / 就绪探针（非 `/api/v1` 前缀） |
| GET | `/version`、`/api/v1/version` | 公开 | 返回版本、提交号及 `chrome_baseline: "Blink/V8 M82"` |
| POST | `/auth/login` | 公开（限流） | `{username,password}` → `{token,expires_at,user}`；同 IP+账号 5 分钟失败 6 次锁 15 分钟 |
| GET | `/auth/me` | 登录 | `{user,workspaces}`；`workspaces[]` 含 `roles`、`is_member`、`can_manage`、`can_review` |
| POST | `/auth/change-password` | 登录 | `{old_password,new_password}` → 新 token/user；旧 token 立即失效 |
| POST | `/auth/logout` | 登录 | 客户端清理 token 即可（服务端无状态 JWT） |
| POST | `/auth/logout-all` | 登录 | 递增本人 `token_version`，吊销全部会话 |

密码策略：长度 10–72 字节且含字母与数字/符号；新建账号和被重置密码账号 `must_change_password=1`，完成改密前除改密相关接口外一律返回 403 `PASSWORD_CHANGE_REQUIRED`。

内置超级管理员：程序内置固定账号 `admin` / `admin@1234`（不可通过配置或环境变量覆盖）。服务每次启动都会确保该账号存在、启用、为 `super_admin` 且 `must_change_password=false`；若库中密码已不是 `admin@1234`，启动时会重置回 `admin@1234` 并递增 `token_version` 吊销旧会话。

## 2. 角色模型速记

- **S** 超级管理员（全局角色，DB 实时校验）：可管理工作区、用户、模板、导出、审计、作废已分配文号；但**申请文号必须是工作区成员**，**审核文号必须同时具备成员身份与 reviewer 角色**。
- **WA** `workspace_admin`（成员角色，可与 reviewer 叠加）：管理成员、模板、导出设置与任务、查看工作区审计与全部号码；**WA 本身不包含审核权限**。
- **R** `reviewer`（成员角色）：审核队列、审核通过/驳回、查看全部号码明细；**不能管理模板、成员、导出，接口不返回 `format_template` token**。
- **普通成员**：申请、本人申请与取消、号码池汇总与本人待审核占用、只读模板预览。

## 3. 用户与工作区管理

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET/POST | `/admin/users` | S | 查询参数 `q,status,page,page_size`；创建 body `{username,display_name,password?}`，不传 password 时响应一次性返回 `initial_password` |
| PATCH | `/admin/users/{uid}` | S | `{display_name?,status?}`（`active`/`disabled`），保护最后超管 |
| POST | `/admin/users/{uid}/reset-password` | S | body 可空 `{password?}` → `{initial_password,must_change_password:1}`，吊销旧会话 |
| POST/DELETE | `/admin/users/{uid}/super-admin` | S | 授予/撤销超管，递增 `token_version`，保护最后超管 |
| GET | `/admin/audit-logs` | S | 全局审计，筛选 `workspace_id,action,date_from,date_to,page,page_size` |
| POST | `/admin/test-data` | S | 生成随机测试数据：不再直接写库，而是复用真实创建流程创建 2–4 个测试工作区与 6–10 个测试账号（统一密码 `test@1234`、无需改密）——逐个记录 `user_created` 审计；创建工作区时初始化默认导出设置、加入初始管理员、写 `workspace_created` 审计并热注册导出调度；审核员/普通成员/跨工作区成员经真实添加成员流程写入 `member_added` 审计；部分账号加入工作区、部分不加入；最后写一条 `test_data_generated` 汇总审计。返回 `{password,workspace_count,user_count,joined_user_count,unjoined_user_count,workspaces,users}` |
| GET/POST | `/workspaces` | 登录 / S | 创建 body `{name,code,admin_user_ids?}`；列表返回当前用户可见摘要 |
| GET/PATCH | `/workspaces/{ws}` | 成员或 S / S | 详情 `{is_member,is_admin,is_reviewer,member_count,pending_count,...}`；修改 `{name,code,status}` |
| GET/POST | `/workspaces/{ws}/members` | WA 或 S | 添加 body `{user_id? 或 username?, roles:[]}`；`roles` 仅可含 `workspace_admin`、`reviewer` 或空数组 |
| PUT/DELETE | `/workspaces/{ws}/members/{uid}/roles`（PUT）或 `/members/{uid}`（DELETE） | WA 或 S | 覆盖角色 / 移除成员；**成员有 pending 申请时移除返回 409** |
| GET/PUT | `/workspaces/{ws}/settings` | WA 或 S | `{export_enabled,export_time,export_timezone,export_retention_count}`，PUT 热重排定时任务 |

## 4. 模板与号码池

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET | `/workspaces/{ws}/templates?status=` | 成员或 S | 普通成员仅 active；仅管理端含 `format_template` 与 `can_manage=true`；项含 `blocks,preview_sample,locked,available_count,reserved_count,application_count` 等 |
| POST | `/workspaces/{ws}/templates` | WA 或 S | `{name,code?,year,blocks,start_number?}`；块类型 `text`（非空文本）、`year`（四位整数且等于 `year`，限 1 个）、`number`（限 1 个） |
| POST | `/workspaces/{ws}/templates/preview` | WA 或 S | `{year,blocks,sample_number?}` → `{year,blocks,format_template,preview_sample}` |
| PUT | `/workspaces/{ws}/templates/{id}` | WA 或 S | `{name,year?,blocks?}`；产生记录后改结构/年份返回 409 `TEMPLATE_FORMAT_LOCKED`，改名允许 |
| POST | `/workspaces/{ws}/templates/{id}/clone` | WA 或 S | `{name?,target_year?,start_number?,disable_source?}` → 201 新模板 |
| POST | `/workspaces/{ws}/templates/{id}/disable`（或 `/enable`） | WA 或 S | 停用后禁止新申请，但存量 pending 申请仍可审核/取消；幂等键重放优先于停用校验 |
| GET | `/workspaces/{ws}/numbers` | 登录 | 汇总 `summary`（available/reserved/allocated/voided/blocked）；`scope=full`（S/WA/R）可看全部明细，`self_pending`（普通成员）仅本人 reserved |

模板规范化规则：`blocks` 在保存时规范化相邻 `text`、移除首尾无意义结构，序列化为内部 `format_template` 并存库；同工作区规范化后的 `format_template` 唯一（防等价格式重复模板），运行期再以 `display_snapshot` 冲突检测兜底跨模板渲染碰撞（碰撞候选标 `blocked`、`display_snapshot=NULL`、写审计后跳过）。

## 5. 申请、审核与作废

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET | `/workspaces/{ws}/applications` | 登录 | 支持 `mine=1,status,template_id,q,date_from,date_to`；普通成员强制本人范围；S/R/WA 默认可看全工作区 |
| POST | `/workspaces/{ws}/applications` | 工作区成员（含 S 若其也是成员） | `{template_id,idempotency_key}`（key 8–120 字符）→ 首次 201，重放 200 `idempotent_replay:true` |
| GET | `/applications/{id}`（经 `/workspaces/{ws}/applications/{id}`） | 本人或 S/R/WA | 申请详情与永久文号快照 `display_snapshot` |
| POST | `/workspaces/{ws}/applications/{id}/cancel` | 本人（S 亦不可越权审） | pending → cancelled，号码回 `available` |
| POST | `/workspaces/{ws}/applications/{id}/approve` | 成员 + reviewer | `{comment?}`；`approved` + 号码 `allocated`，并发/重复操作返回 409 `APPLICATION_STATE_CONFLICT` |
| POST | `/workspaces/{ws}/applications/{id}/reject` | 成员 + reviewer | `{comment}` **必填**；`rejected` + 号码回池 |
| POST | `/workspaces/{ws}/applications/{id}/void` | 实时 DB 超管 S（允许非成员跨区作废） | `{reason}`（或 `comment`）必填 ≤500 字；`voided` 永久占位**绝不回池** |

实际路由以上路径均在 `/workspaces/{ws}` 下挂载（如 `/api/v1/workspaces/{ws}/applications/{id}/approve`）。

## 6. 导出与审计

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET | `/workspaces/{ws}/exports` | WA 或 S | `{items,latest_succeeded,next_scheduled_at,total,...}` |
| POST | `/workspaces/{ws}/exports/run` | WA 或 S | body 直接为筛选对象 `{status?,template_id?,date_from?,date_to?}`；新任务 201 `created=true`，已有运行中任务 202 `created=false` 复用 |
| GET | `/exports/{job_id}` | S 或该工作区 WA | `{job}`（`status,row_count,file_size,file_name,error_message,has_file` 等） |
| GET | `/exports/{job_id}/download` | S 或该工作区 WA | 下载 xlsx；若已被保留策略清理返回 `EXPORT_FILE_EXPIRED`（历史任务记录仍保留） |
| GET | `/exports/latest?workspace_id=<id>` | S 或该工作区 WA | 最近一次成功导出 `{job}`（无则 `job:null`） |
| GET | `/workspaces/{ws}/audit-logs` | WA 或 S（R 403） | 只增不改删的操作审计（含 `before/after` 快照、IP、UA、`request_id`） |

导出安全：仅导出已审批通过（或显式指定）申请；使用 `(created_at, id)` 游标流式读取避免大事务与深分页遗漏；以 `= + - @` 等开头的文本单元格自动加 `'` 前缀防 Excel 公式注入；文件先写 `<job>.tmp.xlsx` 再原子 `rename`。
