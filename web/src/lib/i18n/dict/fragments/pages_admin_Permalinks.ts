import type { Dictionary } from '../../plural';

/** 来源：`web/src/pages/admin/Permalinks.tsx` 与文章固定链接配置。 */
const fragment: Dictionary = {
  文章固定链接: 'Article permalinks',
  朴素: 'Plain',
  '旧版类型路径（兼容）': 'Legacy type path (compatible)',
  常用设置: 'Common settings',
  '可用占位符 %year%、%monthnum%、%day%、%hour%、%minute%、%second%、%postname%、%post_id%、%category% 和 %author%。':
    'Available placeholders: %year%, %monthnum%, %day%, %hour%, %minute%, %second%, %postname%, %post_id%, %category% and %author%.',
  固定链接结构: 'Permalink structure',
  '选择您的站点所要使用的固定链接结构。纳入 %postname% 标签能让链接更容易理解，也能帮助您的文章在搜索引擎中有更好的排名。':
    'Choose the permalink structure for your site. Including the %postname% tag makes links easier to read and can help your articles rank better in search engines.',
  '如果您喜欢，您可以在此给您的分类和标签自定义 URL。例如，使用 topics 作为您的分类前缀后，分类链接会变成 {origin}/topics/uncategorized/。如果您留空此处，将使用默认值。':
    'You can give your categories and tags custom URLs here. For example, a topics category base makes category links look like {origin}/topics/uncategorized/. Leave these fields empty to use the defaults.',
  分类前缀: 'Category prefix',
  标签前缀: 'Tag prefix',
  '分类前缀和标签前缀不能相同。': 'The category and tag prefixes cannot be the same.',
  '前缀只能包含字母、数字、连字符和下划线，且不超过 40 个字符。':
    'A prefix may only contain letters, numbers, hyphens and underscores, up to 40 characters.',
  '留空使用默认值 category。例如填写 topics，分类地址变为 /topics/分类名/。':
    'Leave empty to use the default category. For example, topics makes category URLs /topics/category-name/.',
  '留空使用默认值 tag。例如填写 topics，标签地址变为 /topics/标签名/。':
    'Leave empty to use the default tag. For example, topics makes tag URLs /topics/tag-name/.',
  '可用标签：': 'Available tags:',
};

export default fragment;
