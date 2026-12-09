# 知识变更记录

> 收尾状态、处置方式（`closure.disposition`）、摘要与引用路径以 `iteration.json` 为唯一真相源；无需在此重复抄写 JSON 字段。

## 可复用发现与回写理由

- 回写快查的代码与知识版本边界、Markdown 整篇省略和完整摘要的约定，以及 Bootstrap 和 Remember 的来源纪律。CLI 行为以 `docs/spec-v2.md` 为准，具体接入和回写步骤由 KET Skill 提供。

## 遗留风险与后续跟进

- 摘要本身大于预算时仍完整输出，此时仅保留页首。Fuga Hook 与 CI 可使用相同参数调用，当前交付在 KET 仓内验证。
