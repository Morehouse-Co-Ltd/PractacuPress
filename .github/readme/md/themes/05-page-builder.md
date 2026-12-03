# 05 · 页面编排：识别、标记与覆盖规则

HTML 主题的页面编排不是「把块塞进 JSON」，而是**服务端识别主题源文件**、编辑器只保存
一组 op、渲染时重新套用。这样主题升级、手动改 HTML 与站长微调可以共存。

## 一、编排器看到的页面

打开 `/admin/theme` 时，前端请求：

```text
GET /api/v1/sites/{siteID}/theme-inspection?page=home
```

`page` 取值：`home` / `article` / `article_edit` / `page:<pageID>` / `template:<id>` /
`extra:<id>`。返回：

```json
{
  "inspection": {
    "theme": "aurora",
    "page": "home",
    "supported": true,
    "components": [
      {
        "id": "hero",
        "name": "开屏",
        "target": "id:hero",
        "fields": [
          {
            "key": "title",
            "label": "主标题",
            "type": "text",
            "value": "把光留在页面上",
            "target": "path:12"
          }
        ]
      }
    ],
    "zones": ["nav", "footer", "content"],
    "source_hash": "…"
  }
}
```

`supported:false` 时 `reason` 是下列之一：

| reason | 含义 / 前端表现 |
| --- | --- |
| `no_theme` | 站点没有已安装的激活主题；提示先选择主题 |
| `no_html_page` | 主题没有为这一页提供 HTML 模板 |
| `no_components` | 页面里没有可识别组件或可修改内容 → 显示「该主题不支持此功能」 |
| `parse_failed` | HTML 无法解析 |

## 二、识别规则（推荐写法）

### 1. 显式标记（首选）

```html
<section data-pp-component="hero" data-pp-id="hero" data-pp-name="开屏">
  <h1 data-pp-field="title" data-pp-label="主标题">把光留在页面上</h1>
  <p data-pp-field="subtitle" data-pp-field-type="textarea">极光专题</p>
  <a data-pp-field="cta" data-pp-field-type="url" data-pp-label="按钮" href="/archive">开始阅读</a>
  <img data-pp-field="cover" data-pp-field-type="image" src="/themes/aurora/assets/html/a.jpg" alt="" />
  <div data-pp-field="promo_on" data-pp-field-type="boolean">促销</div>
</section>
```

| 标记 | 作用 |
| --- | --- |
| `data-pp-component="<name>"` | 声明一个组件区块 |
| `data-pp-id="<id>"` | 稳定目标 id；主题升级后改动仍能套用。推荐每个组件都写 |
| `data-pp-name` | 编排器里显示的名称（缺省用 component 名） |
| `data-pp-field="<key>"` | 声明一个可修改字段 |
| `data-pp-field-type` | `text`（默认）/ `textarea` / `url` / `image` / `boolean` |
| `data-pp-label` | 字段显示名（缺省用 key 或语义标签） |
| `data-pp-editable` | 没有 `data-pp-field` 时的通用可编辑标记 |

### 2. 语义回退（没有标记时）

只要页面有下文可识别的结构，编排器仍能提供基础编辑：

- 组件 = `<main>`（没有则 `<body>`）的顶层元素子节点（`section`、`article`、`div`…）；
- 字段 = 其中的 `h1`–`h6`、`p`、`blockquote`、`figcaption`、`img`、`a`、`button`；
- 字段类型由标签推断：标题/正文/图片/链接/按钮文字。

语义回退没有稳定 id，目标用源码的元素顺序（`path:<n>`）。**改动主题 HTML 的顺序会让旧
覆盖错位**；要长期维护请加 `data-pp-id` / `data-pp-field`。

### 3. 不会被编排的内容

- `data-pp-zone` 的宿主区域（导航、页脚、公告、正文、meta、编辑区、组件区）整棵子树跳过；
- `<script>`、`<style>` 文本不进入字段；
- 同一目标重复（例如复制了带同一个 `data-pp-id` 的区块）只取第一个；不要在手写 HTML 里
  复制固定 id 的组件片段。

## 三、覆盖数据（ops）

保存在站点设计文档：

```json
"theme_edits": {
  "aurora": {
    "home": {
      "version": 1,
      "ops": [
        { "op": "set_text", "target": "id:hero.title", "value": "新的标题" },
        { "op": "set_attr", "target": "id:hero.cta", "attr": "href", "value": "/archive" },
        { "op": "set_image", "target": "id:hero.cover", "value": "/themes/aurora/assets/html/b.jpg" },
        { "op": "hide", "target": "id:promo", "hidden": true },
        { "op": "move", "target": "id:features", "before": "id:hero" },
        { "op": "insert_component", "component": "pricing", "zone": "components", "index": 2 }
      ]
    }
  }
}
```

| op | 字段 | 规则 |
| --- | --- | --- |
| `set_text` | `target`, `value` | 纯文本，服务端转义；≤4000 字符 |
| `set_attr` | `target`, `attr`, `value` | `attr` 只允许 `href`/`src`/`alt`/`title`/`poster`/`class`/`role`/`aria-label`；URL 属性做协议检查 |
| `set_image` | `target`, `value`, `alt?` | `src` 必须是安全 URL；`alt` ≤300 |
| `hide` | `target`, `hidden?` | 默认隐藏；写 `hidden` 属性 |
| `move` | `target`, `before?`/`after?` | 移动节点；目标不存在或形成环时跳过 |
| `insert_component` | `component`, `zone?`, `index?` | 组件必须在清单里声明；zone 缺省 `components`，找不到则放 `<main>` 末尾 |

限制：每页 ≤300 条 op；target ≤200 字符；页面 key 必须合法；无效 op 静默跳过（不会 500）。
op 在宿主区域注入**之前**应用，所以永远不能改导航/页脚这类宿主内容。

## 四、编排器里的操作

- 左侧：识别出的组件列表，可选中、上移/下移（写 `move`）、隐藏/显示（写 `hide`）；
- 右侧：当前组件的字段，输入即写 op（文字/链接/图片/布尔）；「恢复默认」删除该 target 的 op；
- 下方/侧栏：主题 `components` 的添加按钮（写 `insert_component`）；
- 顶部：页面选择、预览地址、刷新预览、「恢复本页默认」（清空该页 ops）；
- 预览：真实主题页面的 iframe；文章页没有可直接预览的公开地址时提示手动填站内路径。

页面 key 与渲染侧的键完全一致：`home`、`article`、`article_edit`、`page:<pageID>`、
`template:<id>`、`extra:<id>`。

## 五、给主题作者的建议

1. **每个想要长期可编排的区块都写 `data-pp-id`**，并保持它在版本间稳定。
2. 组件边界放在 `<section>`/`<article>` 这类语义容器上，字段放在真正承载内容的叶子上。
3. 不要让一个字段包住另一个组件；字段不进入嵌套组件内部。
4. 不要把导航/页脚/正文写进 `data-pp-component`；这些是宿主区域。
5. 改版时如果必须调整结构，在发布说明里写清哪些 id 变了；旧 op 会被跳过而不是报错。
6. 识别不到时打开编排页会显示不支持说明——这不是错误，而是提示按 [09](./09-development-standards.md)
   的写法调整。
