#!/usr/bin/env python3
"""Print everything a page holds that a reader could find a name in, numbered, and what has to be looked at.

usage: deck-text.py <page.html>

Covers text, comments, attribute values, scripts and styles. An inline tag doesn't split a name;
entities are decoded. Only numbers that draw (`d`, `x`, `points`) are left out. Pictures, drawings,
frames and recordings are listed as LOOK: their content isn't text. The last line counts both.
"""
import re
import sys
from html.parser import HTMLParser

INLINE = {'a', 'abbr', 'b', 'bdi', 'cite', 'code', 'em', 'font', 'i', 'kbd', 'mark', 'q', 's', 'small', 'span',
          'strong', 'sub', 'sup', 'tspan', 'u', 'var', 'wbr'}
SEEN = {'img', 'image', 'svg', 'video', 'audio', 'iframe', 'embed', 'object', 'canvas', 'source'}
QUIET = {'width', 'height', 'viewbox', 'd', 'x', 'y', 'x1', 'x2', 'y1', 'y2', 'cx', 'cy', 'r', 'rx', 'ry', 'transform',
         'points', 'charset'}
DATA = re.compile(r'data:[\w.+-]+/[\w.+-]+(?:;[\w=.-]+)*,[^\s"\')]*')
CSS_FILE = re.compile(r'url\(\s*["\']?([^"\')]+)')


class Page(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.where, self.slides, self.inside = 'page', 0, None
        self.text, self.lines, self.look = '', [], []

    def put(self, kind, text, seen=False):
        if not seen:
            for data in DATA.findall(text):
                self.look.append('%s: a file inside the page, %s' % (self.where, data[:30]))
        text = ' '.join(DATA.sub('(data)', text).split())
        if text:
            self.lines.append('%s %s: %s' % (self.where, kind, text))

    def style(self, kind, text):
        self.put(kind, text)
        for name in CSS_FILE.findall(DATA.sub('', text)):
            self.look.append('%s: a file in a style, %s' % (self.where, name))

    def flush(self):
        text, self.text = self.text, ''
        self.put('text', text)

    def handle_starttag(self, tag, attrs):
        values = {k: v or '' for k, v in attrs}
        if tag not in INLINE:
            self.flush()
        if 'slide' in values.get('class', '').split():
            self.slides += 1
            self.where = 'slide %d' % self.slides
        look = tag in SEEN or (tag == 'input' and values.get('type', '').lower() == 'image')
        for name, value in attrs:
            if value and name == 'style':
                self.style('<%s style>' % tag, value)
            elif value and name not in QUIET:
                self.put('<%s %s>' % (tag, name), value, seen=look)
        if look:
            source = values.get('src') or values.get('href') or values.get('xlink:href') or values.get('data') or ''
            self.look.append('%s: <%s> %s' % (self.where, tag, DATA.sub('(data)', source)))
        if tag in ('script', 'style'):
            self.inside = tag

    def handle_endtag(self, tag):
        if tag not in INLINE:
            self.flush()
        if tag == self.inside:
            self.inside = None

    def handle_data(self, data):
        if self.inside:
            for line in data.splitlines():
                (self.style if self.inside == 'style' else self.put)(self.inside, line)
        else:
            self.text += data

    def handle_comment(self, data):
        self.put('comment', data)

    def unknown_decl(self, data):
        self.put('text', data)

    def handle_pi(self, data):
        self.put('comment', data)


def main(path):
    page = Page()
    with open(path, 'rb') as f:
        raw = f.read()
    try:
        text = raw.decode('utf-8-sig')
    except UnicodeDecodeError:
        text = raw.decode('cp1252', 'replace')
        print('not UTF-8: read as Windows-1252, so look at the page too')
    page.feed(text)
    page.close()
    page.flush()
    for number, line in enumerate(page.lines, 1):
        print('%4d  %s' % (number, line))
    for line in page.look:
        print('LOOK  ' + line)
    print('read: %d slides, %d lines, %d to look at' % (page.slides, len(page.lines), len(page.look)))


if __name__ == '__main__':
    if len(sys.argv) != 2 or sys.argv[1].startswith('-'):
        sys.exit(__doc__.strip())
    main(sys.argv[1])
