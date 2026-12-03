# 06 · 组件（`component/`）

组件是主题提供给编排器的**可添加片段**：站长在页面编排里点一下，就把这段 HTML 插入到
当前页面。组件不写 React、不写额外 JSON，全部信息在 `theme.json` 的 `components[]` 里。

## 一、目录

默认 `assets/component/`（`folders.component` 可改）：

```text
assets/component/
├── pricing.html       # 片段本身（必须有）
├── pricing.css        # 可选：样式
└── pricing.js         # 可选：行为（外链，CSP 要求）
```

片段文件**必须存在**；声明的组件缺文件会在导入时被拒绝。CSS/JS 不会自动加载，需要由
使用它的页面或主题全局样式引用（绝对路径 `/themes/<id>/assets/component/...`）。

## 二、声明

```json
"components": [
  {
    "id": "pricing",
    "name": "价格表",
    "description": "三档价格与购买按钮。",
    "group": "营销",
    "file": "pricing.html",
    "schema": [
      { "key": "title", "label": "标题", "type": "text", "default": "价格" },
      { "key": "highlight", "label": "推荐档", "type": "select",
        "options": [{ "value": "pro", "label": "专业版" }], "default": "pro" }
    ]
  }
]
```

| 字段 | 说明 |
| --- | --- |
| `id` | 必填，`^[a-z0-9][a-z0-9_-]{1,63}$`，主题内唯一 |
| `name` | 必填，编排器里的名称 |
| `description` / `group` | 可选，工具提示与分组 |
| `file` | 必填，相对 `folders.component`，`.html` |
| `schema` | 可选，字段协议与主题设置相同（`key/label/type/default/options/...`） |

最多 60 个组件；单文件 ≤256 KiB。

## 三、片段怎么写

片段就是一段 HTML，推荐使用与页面相同的标记，让插入后仍然可识别：

```html
<section data-pp-component="pricing" data-pp-name="价格表">
  <h2 data-pp-field="title">价格</h2>
  <ul class="pp-pricing">
    <li><strong>基础版</strong><span>¥0</span></li>
    <li><strong>专业版</strong><span>¥99</span></li>
  </ul>
  <a data-pp-field="cta" data-pp-field-type="url" href="/contact">联系我们</a>
</section>
```

注意：

- **不要在片段里写固定的 `data-pp-id`**：同一组件可能被插入多次，重复 id 会让编排目标
  只命中第一个。用 `data-pp-name` 或普通 class 表达语义。
- 片段会被插入到页面的 `data-pp-zone="components"`（找不到时放 `<main>` 末尾）；放进
  `<head>`、导航或页脚不会生效。
- 片段内的脚本必须外链；内联 `<script>` 会被 CSP 拒绝。
- 样式建议加自己的命名空间（例如 `.pp-pricing`），避免污染整个页面。

## 四、属性（schema）

`schema` 描述组件的可配置项，供编排器展示与后续属性编辑使用。当前版本的插入操作使用
片段里的默认内容；`schema` 先作为元数据保存。需要按实例改文字时，优先在片段里用
`data-pp-field`，插入后再选字段改（字段目标属于页面结构，和普通区块一致）。

## 五、插入规则

- 每次插入写一条 `insert_component` op：
  `{ "op": "insert_component", "component": "pricing", "zone": "components", "index": 2 }`；
- 组件必须在当前主题清单里声明，否则服务端跳过（不会报错）；
- `index` 可以省略，省略时追加到区域末尾；
- 一个页面可以重复插入同一个组件；删除通过编辑器删除对应 op（当前编辑器以「恢复本页
  默认」或撤消为主，后续会加逐条删除）。

## 六、与主题设置的区别

| | 主题设置 `settings` | 组件 `components` |
| --- | --- | --- |
| 作用范围 | 整个站点的一套值 | 每次插入的一段页面内容 |
| 保存位置 | `customization.theme_settings` | `customization.theme_edits` 的 op |
| 谁编辑 | 「主题设置 → 主题自定义」 | 「页面编排」的组件面板 |
| 典型用途 | 眉题、按钮文案、开关 | 价格表、FAQ、行动号召区块 |
