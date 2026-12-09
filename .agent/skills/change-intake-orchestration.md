# Change Intake Orchestration

## 职责与触发

当调用方已经提供一份 sealed、exact canonical WorkIntent v1，并且当前任务只需要验证该声明的结构、自摘要与资源边界时，使用本 Skill 的 ADR-0131 portable branch。它不从自然语言、告警、debt、repository 或环境推导 WorkIntent，也不完成 change intake、G0、materiality/scope 评估、计划、DAG、routing、Run 或生命周期编排。

WorkIntent 中的 origin、requester、declared owner、references、timestamps、materiality、scope 与 all-false attestations 都是 caller declaration。结构 PASS 不认证任何 principal，不解析任何 reference，也不产生 truth、authority、permission、completion、execution、persistence 或 effect。

## Portable exact-validation SOP

1. 仅接受调用方已经封存的 exact `forgeos.work-intent/v1` canonical JSON bytes；不得 author、补全、排序、trim、repair 或 reseal。
2. 先在 package root 运行 `python3 -I -B scripts/check_package.py`；package closed-manifest、mode、hash、path、link 或 descriptor boundary 任一失败即停止。
3. 以零参数运行 `python3 -I -B scripts/validate_declared_work_intent.py`，把原始语义 bytes 送入 stdin 并到达 explicit EOF。输入上限 262,144 bytes；N+1、terminal LF、whitespace、非 canonical JSON 或 digest drift 均拒绝。
4. 只有 exit `0`、empty stderr 与 frozen marker 加一个 LF 同时成立才接受结构结果。任一非零结果都丢弃 stdout；错误信息不得回显输入或 semantic detail。
5. handoff 必须保留 input digest、两个脚本的 exit、exact marker 和全部 non-capability boundary；不得继续注册、route、approve、persist 或 execute。

## 禁止与边界

- 不读取 repository、workspace、environment、clock、identity、reference target、Claim/Evidence、policy、Approval、Grant、database、network、provider、model、subprocess、Run、RunJournal 或 lifecycle store 来补充输入。
- 不把 Schema-only PASS、self-digest、declared principals、status、freshness 或 success marker解释为 authenticated origin/requester/owner、reference resolution、materiality/scope verdict、G0 closure、routing、approval、permission、truth、currentness、completion、execution、persistence 或 effect。
- 不把该 portable validator 描述为完整 `change-intake-orchestration`。parent capability、WorkIntent authoring/admission、DAG、budget、recovery、SoD、Run 与 lifecycle 仍保持开放。
- Package checker 只证明其有界观察期间的 bytes；checker 与单独启动的 validator 之间没有 atomic check-to-use，也不认证 interpreter、host 或 publisher。
