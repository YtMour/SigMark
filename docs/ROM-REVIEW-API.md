# ROM 复核接口（给智能体读，不是给眼睛看）

> 目标读者：**智能体**与**ROM 团队**。
> 解决的问题：每改一版 ROM 都要看报告，但不可能每次都开网页做视觉判断。

接口分两个，输入不同，输出同一套结构：

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| `GET` | `/api/admin/reports/{id}/rom-review?baseline=auto\|model\|soc\|all` | 已入库报告 |
| `POST` | `/api/admin/rom-review?baseline=...` | 还没入库的报告文件（不必先上传） |

两者都要 admin 令牌 + `X-SigMark-Admin: 1`。POST 体上限 512 KB，接受裸报告 JSON 或 `{"report": {...}}`。

```bash
# 已入库
curl -s -H "Authorization: Bearer $SIGMARK_ADMIN_TOKEN" -H 'X-SigMark-Admin: 1' \
  "http://192.168.1.114:48272/api/admin/reports/<reportId>/rom-review"

# 未入库（拿到文件就问）
curl -s -X POST -H "Authorization: Bearer $SIGMARK_ADMIN_TOKEN" -H 'X-SigMark-Admin: 1' \
  -H 'Content-Type: application/json' --data-binary @report.json \
  "http://192.168.1.114:48272/api/admin/rom-review?baseline=model"
```

## 一、先读这三个字段

```json
{ "verdict": "suspicious | plausible | insufficient-baseline",
  "verdictText": "一句话结论，可直接引用",
  "summary": "多行摘要，与 verdict 一致" }
```

`checks[]` 是它据以复核的逐通道证据，`nextSteps[]` 是下一步动作，`caveats[]` 是这份结论的边界。
**verdict 与 summary 永不矛盾**——测试钉住了这一点。

## 二、通道分三类（这是接口的核心）

| kind | 通道 | 含义 |
| --- | --- | --- |
| `machine-constant` | `cpu.cpuParts` `cpu.cpuCapacity` `memory.cmaTotal` `runtime.glesRenderer` | 同一台设备刷 ROM **不该变**。变了只有三种解释：内核被改、不是同一台设备、值被伪造 |
| `rom-changeable` | `system.buildId` `system.release` `system.patch` `system.selinux` `system.selinuxPolicy` `environment.overlayDeviceCodename` `environment.verifiedBoot` | 本来就该变，变了不构成任何结论 |
| `emulator-signal` | `system.bootQemu` `system.virtualModules` | 出现即模拟器/注入；真机上「没有这一条」是正常形状 |

每个通道给 `status` 与 `severity`：

| status | 含义 |
| --- | --- |
| `same-as-baseline` | 与真机基线里的某个值相同 |
| `differs-from-baseline` | 基线里没有这个值 |
| `contradicts-declared-hardware` | **登记表里声明的芯片长不出这个值**（自证矛盾，与基线无关） |
| `matches-another-hardware` | 这个值恰好是**另一台**真机的值（伪装最典型的形状） |
| `target-silent` | 目标报告没有这条通道（字段集更旧或读取被拒） |
| `baseline-silent` | 基线里没有任何真机提供这条通道 |

## 三、判据顺序（不可调换）

1. **登记表矛盾**：声明的 SoC 在 `socProfiles` 里登记了核集/GPU/算力/CMA，而实测值长不出来。
   只依赖仓库登记表，**不依赖基线**，所以新机型也能立刻判。
2. **命中别机真值**：值等于另一台真机的固件常量。带一道闸——若声明的芯片本身能产出这个值，
   就不算抄来（`0x802`/`0x803` 是 A75/A55 的 part id，多颗芯片共用，这是正常硬件重叠）。
3. **与基线不同**：强度取决于基线段。`whole-library` 段只说明「库里没有这台机器」，记 `info` 不记 `high`。

顺序写反会出真事故：线上有报告声明 `sm8550`、实测核集是 Tensor G1 的 `0xd05+0xd0b+0xd44`，
而这个值在基线里**确实存在**（属于 gs101 真机）。若先比基线，就会得出「与真机一致」，
把自证矛盾洗成清白。**「与某台真机一致」从来不等于「与你声明的机器一致」。**

## 四、基线段

`baseline=auto`（默认）按 `same-model` → `same-soc` → `whole-library` 依次挑选，
挑选结果写在 `baseline.segment` 里。基线只含 `origin='real'` 的报告：
伪装样本（`forge`）与未归簇样本（`unknown`）不进基线——拿伪造值证明清白是自欺。

基线少于 2 份时 verdict 一定是 `insufficient-baseline`，不猜。

## 五、`previousSubmission`：这一版改了什么

GET 路径会找同一资产上更早的一份报告，给出 `changed[]`（含 from/to）、`sameCount`、
`onlyPrevious` / `onlyTarget`。它回答「我的改动生效了吗」，与 `baseline` 回答的
「这台机器像不像真的」是两个问题，不要混读。

## 六、实测（2026-11-30，线上 11 份真机基线）

| 报告 | 机型 / 声明 | verdict | 依据 |
| --- | --- | --- | --- |
| `e81b58de` | SM-S911B / sm8550 | `suspicious` | 实测核集 `0xd05+0xd0b+0xd44` 是 Tensor G1 的，登记表里 sm8550 长不出 |
| `7927fd7e` | NE2213 / sm8450 | `plausible` | 硬件常量与基线一致，差异都在 ROM 可改通道 |
| `d3edce2e` | SM-S911B / sm8550 | `plausible` | 同上 |
| `c7683ca2` | MI 8 / sdm845 | `plausible` | 同上 |

注意 `7927fd7e` 与 `d3edce2e` 与 `e81b58de` 落在**同一个资产编号**下——同一份 installation key
被三台不同设备复用（见 `ROADMAP-V2.md` 第三节）。这是资产级结论目前最大的失真来源。
