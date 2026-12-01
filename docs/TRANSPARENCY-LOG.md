# 透明日志的设计取向：现在私有，将来可公开

> 这份文档只回答一个问题：**日志该建多公开？**
> 结论先行：**现在全私有，但按「公开发布」的形状建**，让将来公开是一次配置翻转，而不是重写。

## 一、先把定位说准

当前阶段：读者只有我们自己。
所以透明日志此刻的价值**不是「对外证明」**，而是三件自我审计：

1. **我们有没有在不知情的时候改写过历史**——迁移、回填、批量修复、改判定链版本，
   任何一次操作都可能让旧包重新算出一个新 digest。日志能证明「这条记录在我们第一次签它的时候就已经存在」。
2. **迁移完整性**：`reports` 表里 53 份报告、11 个资产、13 张表，任何一次 DDL 或回填都可能静默丢行。
   日志的 `seq` 单调且不复用，丢行会立刻表现为「某段 seq 不见了」。
3. **回归基线**：判定链升级时，同一份包在不同 `scoreVersion` 下会算出不同的值。
   日志固定住「包当时长什么样」，让「结论变了」和「包变了」这两件事可区分。

**必须诚实的边界**：没有第二方之前，日志证明不了「我们没有能力改」。它只能证明
「按当前日志结构，我们没改过」。这个区别要写在 README 里，否则会变成自我安慰。

## 二、为什么要按公开的形状建

如果将来要给外部看（客户/审计/监管），重做的成本几乎全在**基础结构**上，不在策略上：

| 建错的方式 | 将来公开时的代价 |
| --- | --- |
| 叶子 = `SHA-256(canonical(package))` | 公开即可被**确认攻击**：任何人猜到包内容都能验证它在不在树里。取证结构已固化，只能整棵树重建 |
| 只存 `seq → digest`，不存树 | 无法给历史条目补发 inclusion proof，等于「从今天起才可证明」 |
| checkpoint 不签名 | 拿不到「时间锚点」，一致性证明没有起点 |
| 允许删行 / 复用 seq | 树永远对不上，重要性直接归零 |

所以现在就要定下四件事，它们**不增加当前工作量，只决定将来的形状**：

1. 叶子加盐：`leaf = SHA-256(0x00 || nonce || canonical(package))`，`nonce` 32 字节随机，随包发放。
2. 树结构按 RFC 9162（Certificate Transparency 的 Merkle 树），`seq` 单调、永不复用。
3. checkpoint = `(tree_size, root_hash)` + Ed25519 签名，定期出（哪怕现在只写到本地文件）。
4. 删报告**不删日志行**；要「遗忘」就删 nonce——叶哈希从此不可验证，但树结构完好。

## 三、加盐不只为了防确认攻击

加盐顺带解决了「只追加」与「可删除」的硬冲突：

- 审计要求：日志永不删除，否则「曾经存在」不可证。
- 数据保护要求：某些记录必须能被遗忘。
- 加盐后两者可同时成立：**日志行在，验证能力没了**。删 nonce 是唯一允许的删除动作，
  它不改树、不断链、不影响其他条目的 inclusion proof。

这是我认为这个系统最优雅的一处设计，也是「先私有、后公开」能够切换的前提。

## 四、三档开关（同一份代码）

| 档 | 公开什么 | 谁能验 | 何时用 |
| --- | --- | --- | --- |
| `log.mode=off` | 什么都没建 | — | 不需要 |
| `log.mode=local`（当前） | 什么都不公开，只本地存树与 checkpoint | 我们自己 | 现在 |
| `log.mode=anchored` | 每日 checkpoint（`tree_size` + `root` + 签名）发布到只读端点 | 任何持包人 | 准备对外时 |
| `log.mode=public` | anchored + 允许外部查询 inclusion/consistency proof | 任何人不需信任我们 | 正式对外 |

切档只改配置与一个发布动作（把 checkpoint 打到公开只读位置），**不需要改叶子格式、不需要重建树**。

## 五、验证方式（离线，不依赖我们的服务）

`evidence-verify` 要从现在的三查扩到四查：

1. 签名（现在有）：包是我们出的。
2. `inputDigest`（现在有）：参数没被改。
3. **inclusion proof**（新增）：这份包在 `tree_size` 对应的树里，位置 `seq`。
4. **consistency proof**（新增）：新的 `tree_size/root` 是对旧 `tree_size/root` 的扩展，没有回滚。

第 3、4 条都只依赖「公开的 checkpoint + 包里的 `nonce/seq/path`」，不发任何网络请求也能验
（前提是 checkpoint 已经用别的方式拿到）。

## 六、明确不做

- 不做删除接口。日志只追加。
- 不做「补录历史条目」。历史的 53 份报告要么从建日志那天起被签入，要么永远没有 inclusion proof——
  这个分界线必须一次划清，不能靠回填补齐（补录会让「时间锚点」失去意义）。
- 不在 `local` 档假装能对外证明。对外说话之前先切到 `anchored`。

## 实现状态（已上线，local 档）

表：`evidence_log(seq IDENTITY, leaf, nonce, tree_size, root, report_id, package_digest, inserted_at)`
与 `evidence_checkpoints(tree_size PK, root, signature, key_id, signed_at)`。只追加，没有 UPDATE/DELETE。

| 端点 | 作用 |
| --- | --- |
| `GET /api/admin/evidence-log` | 最近的日志行（seq、leaf、packageDigest、写入时间） |
| `GET /api/admin/evidence-log/checkpoint` | 当前树头 + Ed25519 签名（treeSize + root 都被签） |
| `GET /api/admin/evidence-log/{seq}/proof` | 收录证明（leafIndex、auditPath、nonce、leaf） |
| `GET /api/admin/evidence-log/proof?first&second` | 一致性证明（证明第二棵树是第一棵的扩展） |

离线验证：`sigmark evidence-log-verify <proof.json> --package <包.json> --key <公钥> [--checkpoint <cp.json>]`
三查：重算叶 → 用 auditPath 重算根 → 校验树头签名。不联网、不读库、不需要令牌。
缺 `--checkpoint` 时第三查明确报 `skipped`，不假装通过。

实测（线上，2026-12-01）：

```
证据日志收录校验：seq=2 treeSize=3
  [ok] leaf-recompute：叶哈希可独立重算且与证明一致。
  [ok] inclusion：这条记录确实在 size=3 的树里（位置 1），重算树根与证明一致。
  [ok] checkpoint：树头签名成立，且 treeSize 与证明一致。
```

并且 Python 侧用独立实现重算过同一个根（见 `docs/TESTING-STRESS-SECURITY.md`）——
两份实现互证，而不是同一段代码自证。

未做（按设计）：53 份历史报告不回填；不自动拆分；不对外发布 checkpoint。