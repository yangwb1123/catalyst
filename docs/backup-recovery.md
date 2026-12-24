# 备份与恢复

## 升级前手动备份

先暂停写入，保留旧版可执行文件。使用**新包**内的程序，先确认帮助中列出了完整的
`backup create`，再对原有状态目录运行以下命令。此时不要先运行会自动迁移的普通 Hub 命令。

```sh
./forge-runtime --help
./forge-runtime --state-dir /path/to/existing-state --json backup create
```

不要省略 `create`。旧版可能将单独的 `backup` 当成项目路径并打开 Hub。
成功时，`backup_file` 相对于状态目录，例如 `backups/hub-v36-manual-<随机串>.sqlite3`。
每次生成新文件，不覆盖旧快照。保存输出中的 `schema_version`、`size_bytes` 和
`sha256`，将快照复制到受保护的独立存储后再核验。单文件包含明文会话、Prompt、工具参数和
运行记录，不包含工作区文件或系统钥匙串。Linux 下备份目录和文件默认权限分别为 0700 和 0600。

命令只接受符合既有结构的私有 WAL 模式 Hub（v1–v36），不会创建或迁移源库。无附属文件时
按静止库读取并复查文件身份。若存在成对的 WAL/SHM，则通过 SQLite 只读连接取得一致快照，
包含已提交的 WAL 数据，SQLite 可能协调 SHM 读锁。命令检查 WAL 头、帧长度和快照的
schema、完整性、外键。检查无法证明所有历史提交都从损坏的 WAL 中恢复，也不校验每条
Run 的业务语义。缺失附属文件、状态变化或校验失败时，请保留现场并暂停升级。

强制中断可能留下私有临时目录 `.hub-backup-*`。只有成功回执与校验一致的快照可作为本次
升级的恢复点。`status` 中的 `backups` 仅统计匹配自动或手动快照命名的普通文件，不验证内容。

## 备份(自动)

不可逆 schema 迁移前,`SqliteHubStore::open` 自动快照现有 hub 到
`state/backups/hub-v<N>-before-upgrade-<ts>.sqlite3`(N = 迁移前版本)。
快照由同一 SQLite 连接执行 `VACUUM INTO`，是包含迁移前已提交 WAL pages 的
一致单文件数据库，而不是对 main file 的裸复制。新建库(version 0)不备份。这是 Stage-06 生产就绪条件
(backup-before-upgrade)的实现;降级→迁移→备份验证测试在
`sqlite_hub_backup.rs`。

如需使用外部工具，可使用 SQLite Backup API、`VACUUM INTO`，或先停止全部 writer 后做离线复制。例如在确认没有并发 writer 时：

```sh
sqlite3 .forge/state/hub.sqlite3 \
  "VACUUM INTO 'backups/manual.sqlite3'"
```

禁止在 writer 活跃时用 `cp` 单独复制 main database，或依次复制 main/WAL/SHM；这些文件并非一个原子快照，顺序复制会产生竞态。

## 升级与回退的 wire 边界

升级前必须显式生成上述一致 Hub 备份，并保留与该快照兼容的旧 binary/package；升级后还要保留与
新数据匹配的新 binary/package。
成功的 Agent read tools（`list_files`、`search_text`、`read_file`，含 allowlisted read）、
`edit_file` 和 `exec_command` 现在写入 content-free Evidence v2，绑定完整 local Attempt/target descriptor、
调用身份与 journal 序号、environment observation，以及 rendered-output SHA-256、byte count 和
truncation flag。只有 Evidence 不含 raw path、arguments、output、workspace content、environment value
或 credential；周围 Hub journal 按既有合同仍保存 raw tool arguments（包括 path、program/argv）与
raw tool output/result；`edit_file` 结果仍含 path 与 before/after digest。WorkspaceEdit-v2 只覆盖现有
本地 create/unique-replace 成功路径；错误与取消不写 evidence，effect-uncertain edit 只留下 pending
`ToolStarted`，不写 `ToolFinished`/Evidence，也不自动重放。其余完整 Local ABI、远程执行与 OS sandbox
不属于此切片。

新 binary 可读 legacy Evidence v1 与历史无 evidence edit；旧预览 binary（包括 `d28fd85fb2dc` 和
`d5044380c6e5`）拒绝 WorkspaceEdit-v2 与其他 v2 journal，即使 SQLite schema 未迁移。自动 pre-migration backup
不保护这种无 schema 迁移的 wire 变更。用配套旧 package 恢复升级前快照只恢复该快照中的数据，
不包含备份之后的新数据，也不是把当前 v2 数据降级；恢复前先保存升级后的 Hub 及配套新 package。

## 恢复

1. 停止所有 forge 进程。
2. 保存故障现场后，按受控恢复流程清理目标位置遗留的 `hub.sqlite3-wal`、`hub.sqlite3-shm` 和 rollback journal，再用一致的单文件快照替换
   `hub.sqlite3`。不要把来源环境的 sidecar 与快照拼接。
3. 先以受控、允许迁移的 mutation-capable Forge 启动路径打开恢复库；旧版本库会自动迁移到当前 schema（迁移本身自动备份，
   恢复现场可再次回退）。普通 journal read 和 semantic read 都不会迁移旧库，不能把只读检查误当成恢复升级步骤。

## 验证

`forge accept` 的 backup 测试覆盖"降级→迁移→备份存在且版本正确"，并验证 hot-WAL 中已提交的 page 会进入一致的 pre-upgrade snapshot。
发行包的离线 smoke 还会执行 `backup create`，独立验证回执字段、文件权限、大小、SHA-256，
并在独立私有 state directory 中检查 integrity/foreign-key、
恢复后的会话列表与完整已完成 Run journal。该检查覆盖本地已完成 Run 的恢复；
生产灾难恢复、跨版本回退和未决外部 effect 的完整演练仍属后续部署验证。

`v8_checkpoint_restores_the_pre_v9_database_without_later_writes` 额外在无并发写入的
合成 Hub 上复用生产备份函数，执行历史 v8→v9 SQL，再把检查点复制到独立目录并以原始
SQLite 只读打开。测试比较逻辑 schema、带类型的整表行集，并检查完整性和外键：升级副本
保留原有数据和后来写入，恢复副本只包含检查点中的 v8 数据。这不验证隐式 `rowid` 或读取
顺序、旧 Forge 二进制兼容性、并发写入下的恢复点，或生产回退。
