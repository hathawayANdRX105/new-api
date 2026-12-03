# 别名/分组统一迁移记录 (alias-owned visibility & routing)

随「模型 = 别名」合并引入。与 `db/route-unit-degroup/` 一样，这是 **Go 启动迁移**
（`dbx.RegisterPostMigration`），不是版本化 `.sql`，在此留档供运维审查与回滚。

## 1. 变更内容

| 领域 | 之前 | 之后 |
|---|---|---|
| 公共模型实体 | `models`（元数据）+ `model_alias_profiles`（路由）两套 | 别名是唯一公共实体：元数据按别名名称投影到 `models` |
| 可见分组 | `alias.visible_groups ∩ channels.group` 求交集后写 `abilities` | `alias.visible_groups` 是唯一来源，直接生成 `abilities`；`channels.group` 不再参与可见性（仅遗留列） |
| 渠道新增模型 | 不会产生别名 → 请求 503、模型广场不可见 | 渠道保存后自动补全别名 profile + `all` 层成员 |
| 禁用状态 | 写 `abilities.enabled`，会被别名重建覆盖 | 新增 `channel_model_disabled(channel_id, model, auto)` 持久化，重建时生效 |
| 模型广场分组 | `abilities` 推导 | 别名 `visible_groups`；为空则别名不进广场 |
| 别名启停 | 无独立开关 | `model_alias_profiles.status`（1 启用 / 2 禁用）；禁用别名不生成 `abilities`、不进 `/api/pricing` |

新增表：`channel_model_disabled`（AutoMigrate）。
新增迁移标记：`model_alias_route_migration_markers` id=3、4。

## 2. 执行时序

1. `AutoMigrate` 创建 `channel_model_disabled`。
2. Post-migration 顺序：`SeedChannelModelRoutes` → `SeedModelAliasDispatchPolicies` →
   `MigrateLegacyAliasRoutes`(1) → `MigrateChannelModelMappingsToAliasRoutes`(2) →
   **`MigrateAliasVisibility`(3)** → **`MigrateAliasDisableState`(4)** →
   `InitializeGatewayConfigRevision`。
3. 启动日志应出现：
   - `alias route migration: N aliases, X members ensured, Z ability sets rebuilt`
   - `alias disable migration: N disabled routes, X durable disable rows added, Y members disabled, Z ability sets rebuilt`

两段迁移均为 **一次性 + 只增不减**（marker 幂等；成员 `ON CONFLICT DO NOTHING`），
失败即拒绝启动（与其他迁移一致）。

## 3. 迁移规则

- **可见分组**：只读别名自己的 `visible_groups`，不再从 `channels.group` 求并集；迁移不修改已有分组。
- **成员补全**：`channel_model_routes` 中存在但别名缺失的 `(channel, key, upstream)` 补到 `all` 层（`DO NOTHING`）。
- **禁用承接**：`channel_model_routes.enabled=false` 的成员改为 `Enabled=false`，并写入 `channel_model_disabled`（auto 标记保留）。
- **能力重建**：每个别名按 `visible_groups × enabled members × 渠道状态 × 禁用表` 重建 `abilities`。
- 别名 `visible_groups` 为空时不会生成能力（该别名对所有人不可见）；日志会列出数量，需人工修复。

## 4. 部署前检查（生产）

1. **全库备份（必须）**
   ```bash
   pg_dump -Fc -h <host> -U <user> <db> > new-api-before-alias-merge-$(date +%F).dump
   ```
2. 预检 SQL（PostgreSQL）：
   ```sql
   -- 别名为空可见组（迁移后仍不可路由，需补分组）
   SELECT alias FROM model_alias_profiles
   WHERE trim(both ',' from visible_groups) = '';

   -- 别名可见组缺少 GroupRatio（会按 1.0 静默计费）
   SELECT p.alias, g
   FROM model_alias_profiles p, unnest(string_to_array(p.visible_groups, ',')) AS g
   WHERE g <> '' AND NOT EXISTS (
     SELECT 1 FROM options o
     WHERE o.key = 'GroupRatio' AND o.value::jsonb ? g
   );

   -- 渠道没有分组（不会再被自动求交集，但历史路由可能缺成员）
   SELECT id, name FROM channels WHERE trim(group) = '';

   -- 统计
   SELECT count(*) FROM model_alias_profiles;
   SELECT count(*) FROM model_alias_route_members;
   SELECT count(*) FROM abilities;
   ```
3. 确认 `GroupRatio` 中存在所有要对外展示的分组。
4. 建议维护窗口内升级（首次迁移会遍历全部别名并重建 abilities）。
5. 自动补全的别名初始没有可见分组，需要在别名页为它选组并启用后才会出现在模型广场。

## 5. 部署步骤

1. 备份数据库。
2. 滚动停旧实例 → 部署新版本 → 启动：
   - 迁移在启动阶段自动执行；观察上述两条迁移日志与退出码。
3. 启动后验证：
   ```sql
   -- 迁移标记
   SELECT id, applied_at FROM model_alias_route_migration_markers ORDER BY id; -- 期望 1,2,3,4

   -- 每个别名的能力数应 = 可见组数 × 启用成员数（同组同渠道去重）
   SELECT a.alias, count(*) FILTER (WHERE ab.enabled) AS enabled_rows
   FROM model_alias_profiles a
   LEFT JOIN abilities ab ON ab.model = a.alias
   GROUP BY a.alias ORDER BY enabled_rows ASC LIMIT 20;

   -- 禁用表承接
   SELECT count(*) FROM channel_model_disabled;
   ```
4. API 冒烟：
   - `GET /api/pricing` 只应包含别名，`enable_groups` 与别名可见组一致；
   - 新建一个测试渠道（含一个新模型）保存后，`GET /api/channel/alias_routes/<新模型>` 应自动出现且含该渠道成员；
   - 管理页「别名」可新建别名、从渠道同步、编辑基本信息与路由/定价。

## 6. 回滚

运行时回滚（不恢复数据库）：

- 旧的 `ALIAS_VISIBILITY_MODE` 开关已删除；可见性只由别名 `visible_groups` 与 `status` 决定，没有环境变量回退路径。
  新增的 `channel_model_disabled` 表与自动补全的别名/成员为**只增数据**，旧版本二进制可忽略。

严格回滚（推荐，若需要完全回到升级前）：

1. 停止新实例。
2. 恢复备份：`pg_restore -c -d <db> <dump>`。
3. 部署旧版本二进制。

注意：回滚后新版本创建过的别名/成员不会存在于备份；升级窗口内产生的业务配置需人工导出。

## 7. 已知影响面

- `channels.group` 不再参与路由资格，仅保留为管理标签/筛选；渠道表单已移除分组字段。
- 新渠道/新模型不会再出现「503 且无入口」：保存渠道即自动生成别名。
- 别名可见组必须存在于 `GroupRatio`，保存时校验，避免 1.0 静默计费。
- 独立渠道/任务/探活路径仍绕过可见性校验（历史行为），不在本次迁移范围内。
