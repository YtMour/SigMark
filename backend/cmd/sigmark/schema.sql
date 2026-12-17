CREATE TABLE IF NOT EXISTS reports (
  id uuid PRIMARY KEY,
  batch varchar(32) NOT NULL,
  request_id uuid NOT NULL,
  received_at timestamptz NOT NULL DEFAULT now(),
  body jsonb NOT NULL,
  UNIQUE (batch, request_id)
);
CREATE INDEX IF NOT EXISTS reports_received ON reports (received_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS reports_batch_received ON reports (batch, received_at DESC, id DESC);
ALTER TABLE reports ADD COLUMN IF NOT EXISTS trashed_at timestamptz;
CREATE INDEX IF NOT EXISTS reports_trash ON reports (trashed_at) WHERE trashed_at IS NOT NULL;
CREATE TABLE IF NOT EXISTS device_assets (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  label varchar(60) NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS asset_installations (
  digest char(64) PRIMARY KEY,
  asset_id uuid NOT NULL REFERENCES device_assets(id)
);
ALTER TABLE reports ADD COLUMN IF NOT EXISTS asset_id uuid REFERENCES device_assets(id);
CREATE INDEX IF NOT EXISTS reports_active_asset ON reports (asset_id,received_at DESC) WHERE trashed_at IS NULL AND asset_id IS NOT NULL;
CREATE TABLE IF NOT EXISTS report_identity_reviews (
  report_id uuid PRIMARY KEY REFERENCES reports(id) ON DELETE CASCADE,
  evidence jsonb NOT NULL
);
CREATE TABLE IF NOT EXISTS admin_sessions (
  digest text PRIMARY KEY,
  credential_version text NOT NULL,
  expires_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS admin_sessions_expiry ON admin_sessions(expires_at);
CREATE TABLE IF NOT EXISTS console_settings (
  singleton boolean PRIMARY KEY CHECK(singleton),
  batch varchar(32) NOT NULL,
  uploads_enabled boolean NOT NULL DEFAULT true
);
-- Keep the reference visible after report purge; never retain a copy of report data here.
CREATE TABLE IF NOT EXISTS regression_baselines (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name varchar(60) NOT NULL,
  report_id uuid NOT NULL,
  expect_unlock boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS regression_baseline_name ON regression_baselines (lower(name));
ALTER TABLE regression_baselines ADD COLUMN IF NOT EXISTS expected_network varchar(12) NOT NULL DEFAULT ''
  CHECK (expected_network IN ('','wifi','cellular','ethernet','vpn','none'));

-- IDs/digests needed for the bounded undo window, separate from public audit.
CREATE TABLE IF NOT EXISTS asset_merge_operations (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  source_id uuid NOT NULL,
  target_id uuid NOT NULL,
  source_label varchar(60) NOT NULL,
  source_created_at timestamptz NOT NULL,
  source_title text NOT NULL,
  target_title text NOT NULL,
  active_moved bigint NOT NULL,
  trash_moved bigint NOT NULL,
  baselines_moved bigint NOT NULL,
  installs_moved bigint NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  undone_at timestamptz,
  target_guard text NOT NULL,
  report_ids text[] NOT NULL,
  install_digests text[] NOT NULL
);
CREATE INDEX IF NOT EXISTS asset_merge_operations_recent ON asset_merge_operations(created_at DESC,id DESC);

-- 管理操作留痕：一次 /api/admin/reports/manage 调用一行（2026-11-27 报告库被整体软删后的整改）。
-- 存的是凭证摘要而不是凭证本身，与 admin_sessions 同一条纪律：拿到这张表也拿不到 token。
-- `report_ids` 是那次请求真实点到的 id（接口上限 30 个），`affected` 是实际改动行数——
-- 两者分开存，是因为 `report_selection_changed` 这条失败路径也必须留下「谁试过」。
CREATE TABLE IF NOT EXISTS report_mutations (
  id bigserial PRIMARY KEY,
  action varchar(8) NOT NULL CHECK (action IN ('trash','restore','purge')),
  report_ids text[] NOT NULL,
  affected bigint NOT NULL,
  outcome varchar(20) NOT NULL CHECK (outcome IN ('applied','selection_changed')),
  actor_kind varchar(16) NOT NULL CHECK (actor_kind IN ('bearer','session','unattributed')),
  actor_digest char(64) NOT NULL,
  at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS report_mutations_recent ON report_mutations (at DESC, id DESC);

-- 硬件簇：设备信息库的第三层主键（见 docs/DEVICE-LIBRARY.md §八点七）。
--
-- `cluster_key` 是「可区分硬件配置」的稳定标识，格式 `socKey|coreSet`。刻意不含 origin
-- （来源记在关系表上，真机与改装样本由 origin 过滤，而不是各占一簇）、不含核数
-- （cpuinfo 截断会造出假簇）、不含 GPU 家族（2026-11-28 实测证明同一块板子的 41 份报告
-- 给出了 8 种渲染器串，它是自述值而不是测出来的量）。
--
-- 这里的行全部是**派生数据**：`POST /api/admin/device-clusters/rebuild` 随时能从 reports
-- 重算出来，删掉不丢信息。分数不落库，簇落库是因为「一台机器几十个声明」这个问题无法靠
-- 单份报告回答。
CREATE TABLE IF NOT EXISTS device_clusters (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  cluster_key text NOT NULL UNIQUE,
  soc_key text NOT NULL,
  soc_label text NOT NULL,
  core_set text NOT NULL,
  reports int NOT NULL DEFAULT 0,
  real_reports int NOT NULL DEFAULT 0,
  forge_reports int NOT NULL DEFAULT 0,
  unknown_reports int NOT NULL DEFAULT 0,
  -- 同一簇内出现过的渲染器家族。多于一个不是数据错误，而是改装证据。
  gpu_variants text[] NOT NULL DEFAULT '{}',
  first_seen timestamptz NOT NULL,
  last_seen timestamptz NOT NULL,
  classified_by varchar(24) NOT NULL,
  rebuilt_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS device_clusters_seen ON device_clusters (last_seen DESC, id DESC);

-- 报告与簇的关系。origin 在这里，不在簇上：同一块主板既产出真机样本也产出改装样本，
-- 而「无 real 画像的机型不许当伪装目标」这条纪律要求两者永远能被分开取。
CREATE TABLE IF NOT EXISTS device_cluster_reports (
  cluster_id uuid NOT NULL REFERENCES device_clusters(id) ON DELETE CASCADE,
  report_id uuid NOT NULL,
  origin varchar(8) NOT NULL CHECK (origin IN ('real','forge','unknown')),
  gpu_family text NOT NULL,
  PRIMARY KEY (cluster_id, report_id)
);
CREATE INDEX IF NOT EXISTS device_cluster_reports_report ON device_cluster_reports (report_id);

-- 缺口队列：这台硬件还缺哪一次采样。`closed_at` 非空表示已经补上，行不删——
-- 「什么时候缺、什么时候补的」本身就是设备库要留下的记录。
CREATE TABLE IF NOT EXISTS cluster_gaps (
  cluster_id uuid NOT NULL REFERENCES device_clusters(id) ON DELETE CASCADE,
  channel text NOT NULL,
  reason text NOT NULL,
  opened_at timestamptz NOT NULL DEFAULT now(),
  closed_at timestamptz,
  PRIMARY KEY (cluster_id, channel)
);

-- 机型级期望值：一台真机量一次，就够立它自己的期望值。
--
-- 为什么不是 SoC 级：实测 8 台真机给出 8 组互不相同的 (cpu_capacity, CmaTotal)
-- （160/498/1024+652、325/828/1024+360、277/832/1024+488、478/1024+244、356/1024+336，
-- 另三台读不到 capacity 但 CMA 分别是 200/172/196 MiB）。这两个量来自内核 OPP 表与设备树，
-- 是**机型级**常量，不是 SoC 级常量。所以「等第二台同 SoC 的机器」永远证明不了 SoC 级不变量——
-- 那不是一个还缺数据的结论，而是一个不存在的结论。
--
-- `samples` 是参与计算的真机样本数（伪装样本一律不进）。`conflicts` 记录同一型号内互相
-- 矛盾的通道；不一致时不取平均、不合并，保留矛盾本身。
CREATE TABLE IF NOT EXISTS device_expectations (
  cluster_id uuid NOT NULL REFERENCES device_clusters(id) ON DELETE CASCADE,
  model_key text NOT NULL,
  model text NOT NULL,
  device text NOT NULL DEFAULT '',
  soc_key text NOT NULL,
  core_set text NOT NULL,
  gpu_family text NOT NULL,
  capacities text NOT NULL DEFAULT '',
  cma_mib int NOT NULL DEFAULT 0,
  samples int NOT NULL DEFAULT 1,
  conflicts text[] NOT NULL DEFAULT '{}',
  measured_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (cluster_id, model_key)
);


-- ---------------------------------------------------------------- 透明日志（local 档）
-- 只追加：没有 UPDATE、没有 DELETE。删报告不删日志行；要「遗忘」就删 nonce，
-- 叶哈希从此不可验证，但树结构完好、其他条目的证明不受影响。
-- seq 用 IDENTITY 且不复用：一次失败事务留下的空洞不该让「第几片叶子」跟着漂移。
CREATE TABLE IF NOT EXISTS evidence_log (
  seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  leaf bytea NOT NULL,
  nonce bytea NOT NULL,
  tree_size bigint NOT NULL,
  root bytea NOT NULL,
  report_id uuid,
  package_digest text,
  inserted_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (report_id, package_digest)
);
CREATE INDEX IF NOT EXISTS evidence_log_seq_desc ON evidence_log (seq DESC);

-- checkpoint = (tree_size, root) + Ed25519 签名。tree_size 是主键：
-- 同一棵树大小只该有一个结论，出现第二个就说明日志被分叉过。
CREATE TABLE IF NOT EXISTS evidence_checkpoints (
  tree_size bigint PRIMARY KEY,
  root bytea NOT NULL,
  signature text NOT NULL,
  key_id text NOT NULL,
  signed_at timestamptz NOT NULL
);

-- 对抗台账（红蓝双向攻坚）。只追加：没有代码会 UPDATE/DELETE 这两张表里的行，
-- 改错了就再记一条更正——错也留痕，否则「上一轮 S 是多少」这件事没法定论。
CREATE TABLE IF NOT EXISTS adversary_moves (
  seq                  bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  side                 text NOT NULL CHECK (side IN ('red','blue')),
  change_text          text NOT NULL,
  channel_seen         text,
  survivability_before double precision,
  survivability_after  double precision,
  next_move            text,
  note                 text,
  created_at           timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS adversary_moves_side_seq ON adversary_moves (side, seq DESC);

-- 盲测集：留作打分、不参与规则设计的设备/机型/ROM 版本。
-- 看板照常显示它，但平均 S 会剔除它——纪律要能被机器执行，否则只是一句口号。
CREATE TABLE IF NOT EXISTS adversary_blind_set (
  label      text NOT NULL,
  kind       text NOT NULL CHECK (kind IN ('asset','model','rom')),
  note       text,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (label, kind)
);

-- 存活率的按天快照：只有当前值时，红蓝双方回答不了「这一轮比上一轮好还是差」。
--
-- 为什么是「按天一行」而不是「每次 GET 一行」：看板会被几个人反复刷新，一次浏览不是
-- 一次实验。按请求落行的话，采样频率就由谁按了几次 F5 决定，趋势图会退化成访问量图。
-- `day` 用 UTC 日界由数据库时钟给出（`(now() AT TIME ZONE 'utc')::date`）：本地日期会让
-- 时区不同的两个写入方把同一天裂成两行。`captured_at` 与 `day` 分开存，是因为
-- 「这一行覆盖哪一天」和「这一行什么时候写的」是两件事，排查时后者才是证据。
CREATE TABLE IF NOT EXISTS adversary_snapshots (
  day             date PRIMARY KEY,
  reports         int,
  assets          int,
  disguised       int,
  consistent      int,
  insufficient    int,
  average_s       real,
  weakest_channel text,
  captured_at     timestamptz
);
-- §1738（2026-12-15 残余轮）：那一刻盲测集清单读没读到。
-- 清单没读到的那一天，平均 S 把保留样本也算了进去——数字换一个总体，趋势图上
-- 却和邻居长得一模一样，「这一轮比上一轮好还是差」就在这一天悄悄换了题。
-- 落状态而不是落布尔：状态词与 /adversary 看板的 blindSetStatus 同一套词汇
-- （excluded / unavailable），空串是这一列存在之前写的行，归一成 excluded。
ALTER TABLE adversary_snapshots ADD COLUMN IF NOT EXISTS blindset_status text NOT NULL DEFAULT '';
-- 规则版本戳（2026-12-17 波0 口径补丁）：这一行的 S 出自哪一版汇总规则。
-- G7 双样本改写动了汇总口径：规则换版那天同一台资产的 S 会跳一格（实测 0.5→0.667），
-- 趋势列若照比，会把规则的功劳记到机器头上。与 blindset_status 同族：
-- 相邻两天规则版本不同就不互比。空串是这一列存在之前写的行，空串自成一版
-- （空 ≠ 新版本），legacy→新版那一天不互比，legacy→legacy 照比。
ALTER TABLE adversary_snapshots ADD COLUMN IF NOT EXISTS rule_version text NOT NULL DEFAULT '';

-- 服务端下发的证明挑战值（一次性）。
-- 为什么落库而不是放内存：容器重启会让内存里的挑战值静默失效，
-- 表现成「明明刚领的挑战值被判无效」，那是最难查的一类问题。
CREATE TABLE IF NOT EXISTS attestation_challenges (
  challenge   text PRIMARY KEY,
  expires_at  timestamptz NOT NULL,
  consumed_at timestamptz,
  issued_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS attestation_challenges_expires
  ON attestation_challenges (expires_at) WHERE consumed_at IS NULL;

-- 诚实基准集：**唯一**能让误报率有分母的东西。
--
-- 为什么单独建表而不是在 reports 上加一列：诚实与否是**采集者的声明**，
-- 不是报告自身的属性。放进 reports 会让判定链有机会读到它——读了就等于
-- 用答案改答案。这里用 asset_id 外键单向引用，判定路径只读 reports。
--
-- expected_band 只允许 A/B：诚实设备被判成 C/D 是**误报**，不是「另一种诚实」。
-- 如果允许写 C/D，这张表就变成「我们会把诚实机器判成可疑，而且我们承认了」，
-- 那么它衡量的就不再是准确率。
CREATE TABLE IF NOT EXISTS baseline_devices (
  asset_id      uuid PRIMARY KEY REFERENCES device_assets(id) ON DELETE CASCADE,
  device_model  text NOT NULL,
  soc           text NOT NULL,
  rom_kind      text NOT NULL CHECK (rom_kind IN ('stock', 'custom')),
  expected_band text NOT NULL CHECK (expected_band IN ('A', 'B')),
  note          text NOT NULL DEFAULT '',
  collected_at  timestamptz NOT NULL DEFAULT now()
);

-- 同一个 SoC 只允许一台诚实基准？不限制。
-- 理由：同一颗芯片的两台设备可以都是诚实的，限制成一台会让「n」永远等于 SoC 种类数，
-- 而误报率需要的是**设备台数**做分母。

-- 逐报告的 ground truth：盲测集准确率的分母。
--
-- 与 adversary_blind_set 的分工：那张表标记「这个 label 属于保留集，不参与调参」，
-- 是**规则设计纪律**；这张表标记「这份报告我们知道它到底是什么」，是**准确率的分子分母**。
-- 两者都需要，但不能合并——一份报告可以进保留集而我们并不知道它的真值。
--
-- verdict 不落库：判定是每次实时算的（reports 只有 body），落一份快照会和代码分叉。
-- 这里只存**人给的标签**，其余全部现算。
CREATE TABLE IF NOT EXISTS report_truth (
  report_id    uuid PRIMARY KEY REFERENCES reports(id) ON DELETE CASCADE,
  ground_truth text NOT NULL CHECK (ground_truth IN ('disguised', 'honest')),
  note         text NOT NULL DEFAULT '',
  labelled_at  timestamptz NOT NULL DEFAULT now()
);
