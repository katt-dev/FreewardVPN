"""Export only the public landing and documents, never the bot or its data.

Run from any directory: python deploy/export_public_site.py
Output: .work/public-site. Intentionally fails if that directory already exists.
"""
from pathlib import Path
import shutil

ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / 'internal/bot/webapp'
DEST = ROOT / '.work/public-site'
FILES = (
    'site.html', 'site.js', 'loader.js', 'language.js', 'style.css', 'site.css',
    'onest.woff2', 'onest-ofl.txt',
    'logo.svg', 'favicon.svg', 'terms.html', 'privacy.html',
    'tariffs.html', 'requisites.html',
)

def main():
    DEST.mkdir(parents=True, exist_ok=False)
    for name in FILES:
        shutil.copyfile(SOURCE / name, DEST / name)
    landing = (DEST / 'site.html').read_text('utf-8')
    landing = landing.replace('href="status.html"', 'href="https://sub.freeward.space:2053/app/status.html"')
    (DEST / 'site.html').write_text(landing, 'utf-8')
    (DEST / 'index.html').write_text(landing, 'utf-8')
    (DEST / '.nojekyll').write_text('', 'utf-8')
    print(f'Exported {len(FILES)+2} public files to {DEST}')

if __name__ == '__main__':
    main()
