export interface PlatformCapture {
  forcedContentHtml?: string;
  titleOverride?: string;
  authorOverride?: string;
  publishedOverride?: string;
  siteOverride?: string;
  warning?: string;
}

// Capture only an identified post/article. Loaded discussions are explicitly
// partial; the extension never claims that virtualized content was fetched.
export function capturePlatform(doc: Document, url: string): PlatformCapture | undefined {
  const parsed = new URL(url);
  const host = parsed.hostname;
  const text = (root: ParentNode, selector: string) => root.querySelector(selector)?.textContent?.trim() || undefined;
  const clean = (node: Element) => {
    const copy = node.cloneNode(true) as Element;
    copy.querySelectorAll('script,style,noscript,button,nav,[hidden],[aria-hidden="true"],.avatar,.actions,.comments-container').forEach(n => n.remove());
    copy.querySelectorAll('img').forEach(img => {
      const src = img.getAttribute('data-src') || img.getAttribute('data-original') || img.getAttribute('src');
      if (src) img.setAttribute('src', new URL(src, url).href);
    });
    copy.querySelectorAll('a[href]').forEach(a => a.setAttribute('href', new URL(a.getAttribute('href')!, url).href));
    return copy;
  };
  if (host === 'x.com' || host === 'twitter.com' || host.endsWith('.x.com')) {
    const id = parsed.pathname.match(/\/status\/(\d+)/)?.[1];
    const posts = Array.from(doc.querySelectorAll('article[data-testid="tweet"]'));
    const post = id ? posts.find(p => {
      const ownLink=p.querySelector('time')?.closest('a[href]');
      return ownLink && new URL(ownLink.getAttribute('href')!,url).pathname.endsWith(`/status/${id}`);
    }) : posts.length === 1 ? posts[0] : undefined;
    if (!post) return { warning: '未确定要保存的帖子，请打开帖子详情或使用选区' };
    const parts = Array.from(post.querySelectorAll('[data-testid="tweetText"], [data-testid="tweetPhoto"], video')).map(n => clean(n).outerHTML);
    return { forcedContentHtml: parts.join('\n'), authorOverride: text(post,'[data-testid="User-Name"]'), publishedOverride: post.querySelector('time')?.getAttribute('datetime') || undefined, siteOverride: 'X', warning: '已保存当前帖子中已加载的文字与媒体，视频仅保留来源链接' };
  }
  if (host.endsWith('xiaohongshu.com')) {
    const post = doc.querySelector('.note-detail-mask, .note-detail, #noteContainer');
    if (!post) return { warning: '未识别笔记详情，请打开单篇笔记后重试' };
    const body = Array.from(post.querySelectorAll('#detail-title,#detail-desc,.note-slider,.media-container')).map(n => clean(n).outerHTML).join('\n');
    if (body) return { forcedContentHtml: body, titleOverride:text(post,'#detail-title'),authorOverride:text(post,'.author-container .name'),siteOverride:'小红书',warning:'仅包含当前已加载的图文，请核对图片数量'};
  }
  if (host.endsWith('reddit.com')) {
    const id = parsed.pathname.match(/\/comments\/([^/]+)/)?.[1];
    if (!id) return {warning:'请打开单个讨论页，或选择要保存的内容'};
    const post = Array.from(doc.querySelectorAll('shreddit-post, .thing.link')).find(n => n.getAttribute('id') === `t3_${id}` || n.getAttribute('data-fullname') === `t3_${id}`);
    if (post) {
      const comments = Array.from(doc.querySelectorAll('shreddit-comment .md, shreddit-comment [slot="comment"], .comment .usertext-body'));
      return {forcedContentHtml:[clean(post).outerHTML,...comments.map(n=>clean(n).outerHTML)].join('\n'),siteOverride:'Reddit',warning:'仅包含当前主帖与已加载回复，折叠或未加载回复未采集'};
    }
  }
  const discourse = doc.querySelectorAll('.topic-post .cooked');
  if (discourse.length) return {forcedContentHtml:Array.from(discourse).map(n=>clean(n).outerHTML).join('\n<hr>\n'),titleOverride:text(doc,'h1'),siteOverride:'Discourse',warning:'仅包含已加载的主楼与回复，未加载内容未采集'};
  if (host.endsWith('medium.com') || host.endsWith('substack.com')) {
    const article = doc.querySelector('article .body.markup, article, .post-content');
    if (article) return {forcedContentHtml:clean(article).innerHTML,siteOverride:host.endsWith('medium.com')?'Medium':'Substack',warning:'仅保存当前可见正文，付费或未加载内容不包含在内'};
  }
  if (host.endsWith('youtube.com') || host.endsWith('bilibili.com')) {
    const description=doc.querySelector('#description-inline-expander, #description, .video-desc-container');
    if(description) return {forcedContentHtml:`<p><a href="${parsed.href.replaceAll('&','&amp;').replaceAll('"','&quot;')}">原视频</a></p>${clean(description).outerHTML}`,siteOverride:host.endsWith('youtube.com')?'YouTube':'Bilibili',warning:'已保存视频链接与已加载简介，不包含视频文件或未显示字幕'};
  }
  return undefined;
}
