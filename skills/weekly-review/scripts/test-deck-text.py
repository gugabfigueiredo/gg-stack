#!/usr/bin/env python3
"""Hide a name in each place a page can hold one, and expect deck-text.py to print it."""
import os
import subprocess
import sys
import tempfile

SCRIPT = os.path.join(os.path.dirname(os.path.realpath(__file__)), 'deck-text.py')
CASES = [
    ('in the text', '<p>for Acme Corp</p>', 'slide 1 text: for Acme Corp'),
    ('split by a tag', '<p>Acme<b>Corp</b></p>', 'AcmeCorp'),
    ('split over lines', '<p>Acme\n   Corp</p>', 'Acme Corp'),
    ('with a fixed space', '<p>Acme&nbsp;Corp</p>', 'Acme Corp'),
    ('with entities', '<p>B&uuml;cher &amp; O&#39;Neil</p>', "Bücher & O'Neil"),
    ('in a drawing', '<svg><text>Acme</text></svg>', 'Acme'),
    ('in an attribute', '<button data-b="Acme failed">x</button>', 'Acme failed'),
    ('in a link', '<a href="https://x.example/acme">x</a>', 'https://x.example/acme'),
    ('in a comment', '<!-- from Acme -->', 'comment: from Acme'),
    ('in a script', '<script>\nconst a = "Acme";\n</script>', 'const a = "Acme";'),
    ('in a style', '<style>.a::after{content:"Acme"}</style>', 'content:"Acme"'),
    ('in a style on a tag', '<i style="background:url(acme.png)"></i>', 'acme.png'),
    ('text without a closing tag', '<p>Acme', 'Acme'),
    ('a picture has to be looked at', '<img src="a.png">', 'LOOK  slide 1: <img> a.png'),
    ('a picture inside the page too', '<img src="data:image/png;base64,AAAA">', 'LOOK  slide 1: <img> (data)'),
    ('a picture in a style too', '<style>.a{background:url(data:image/png;base64,AAAA)}</style>', 'LOOK  slide 1: a file inside'),
    ('in a class', '<p class="acme-logo">x</p>', 'acme-logo'),
    ('in a style after a semicolon', '<style>.a{content:"a;Acme"}</style>', 'a;Acme'),
    ('in an import', '<style>@import "acme.css";</style>', 'acme.css'),
    ('in a variable of a style', '<p style="--label:\'Acme\'">x</p>', "--label:'Acme'"),
    ('in a CDATA block', '<svg><text><![CDATA[Acme]]></text></svg>', 'Acme'),
    ('in code that looks like a data link', '<script>f({data:rows,customer:names.acme})</script>', 'names.acme'),
    ('a drawing has to be looked at', '<svg><path d="M0 0"/></svg>', 'LOOK  slide 1: <svg>'),
    ('a file in a style has to be looked at', '<style>.a{background:url("shot.png")}</style>', 'LOOK  slide 1: a file in a style, shot.png'),
    ('a picture as a button', '<input type="image" src="a.png">', 'LOOK  slide 1: <input> a.png'),
    ('a picture inside the page counts once', '<img src="data:image/png;base64,AAAA">', ', 1 to look at'),
    ('everything is counted', '<p>a</p><p>b</p><img src="a.png">', 'read: 1 slides, 4 lines, 1 to look at'),
]
failed = 0
for name, body, want in CASES:
    with tempfile.NamedTemporaryFile('w', suffix='.html', encoding='utf-8') as f:
        f.write('<section class="slide demo">' + body)
        f.flush()
        out = subprocess.run([sys.executable, SCRIPT, f.name], capture_output=True, text=True).stdout
    failed += want not in out
    print('%s  %s%s' % ('PASS' if want in out else 'FAIL', name, '' if want in out else ': ' + out))
with tempfile.NamedTemporaryFile(suffix='.html') as f:
    f.write('<p>Bücher</p>'.encode('cp1252'))
    f.flush()
    out = subprocess.run([sys.executable, SCRIPT, f.name], capture_output=True, text=True).stdout
    good = 'Bücher' in out and 'not UTF-8' in out
    failed += not good
    print('%s  a page that isn\'t UTF-8' % ('PASS' if good else 'FAIL'))
sys.exit(bool(failed))
