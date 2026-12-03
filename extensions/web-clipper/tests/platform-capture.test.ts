import { expect, it } from 'vitest';
import { extractFromDocument } from '../src/content/extractor';

it('captures the linked X post with quoted text and photos, excluding another post', () => {
 const doc=new DOMParser().parseFromString(`<main><article data-testid="tweet"><a href="/a/status/42"><time datetime="2026-12-03">time</time></a><div data-testid="User-Name">Author</div><div data-testid="tweetText">Main post</div><div role="link"><div data-testid="tweetText">Quote</div></div><div data-testid="tweetPhoto"><img src="https://pbs.twimg.com/a.jpg"></div><button>Reply</button></article><article data-testid="tweet"><a href="/b/status/43">Other</a><div data-testid="tweetText">Unrelated</div></article></main>`,'text/html');
 const page=extractFromDocument(doc,'https://x.com/a/status/42');
 expect(page.articleHtml).toContain('Main post');expect(page.articleHtml).toContain('Quote');expect(page.articleHtml).toContain('a.jpg');expect(page.articleHtml).not.toContain('Unrelated');expect(page.articleHtml).not.toContain('Reply');expect(page.author).toBe('Author');
});

it('keeps loaded Discourse replies and discloses partial capture',()=>{
 const doc=new DOMParser().parseFromString(`<h1>Discussion</h1><article class="topic-post"><div class="cooked">First</div></article><article class="topic-post"><div class="cooked">Reply text</div><button>Like</button></article>`,'text/html');
 const page=extractFromDocument(doc,'https://forum.example.org/t/discussion/42');
 expect(page.articleHtml).toContain('First');expect(page.articleHtml).toContain('Reply text');expect(page.articleHtml).not.toContain('Like');expect(page.extractionWarning).toContain('已加载');
});

it('keeps Xiaohongshu gallery images with the selected note',()=>{
 const doc=new DOMParser().parseFromString(`<div class="note-detail-mask"><div id="detail-title">Title</div><div id="detail-desc">Description</div><div class="author-container"><span class="name">Writer</span></div><div class="note-slider"><img data-src="https://img.example.org/one.jpg"><img src="https://img.example.org/two.jpg"></div><div class="comments-container">Unrelated comment</div></div>`,'text/html');
 const page=extractFromDocument(doc,'https://www.xiaohongshu.com/explore/abc');
 expect(page.articleHtml).toContain('Description');expect(page.images).toHaveLength(2);expect(page.articleHtml).not.toContain('Unrelated comment');
});
