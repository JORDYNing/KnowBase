#!/usr/bin/env python3
"""Build a self-contained intro page using the repository's existing assets."""
import argparse
from pathlib import Path
import shutil


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path, help="new output directory")
    output = parser.parse_args().output.resolve()
    source = Path(__file__).resolve().parent
    root = source.parents[1]
    html = (source / "index.html").read_text(encoding="utf-8")
    brand_path = "../../website-docs/homepage/public/docs/_home/brands/"
    icon_lookup = "const A=f=>f==='feishu.svg'?'../../frontend/src/assets/img/im/feishu.svg':BRANDS+f;"
    if html.count(brand_path) != 1 or html.count(icon_lookup) != 1:
        parser.error("intro asset references changed; review standalone packaging")
    html = html.replace(brand_path, "assets/brands/")
    html = html.replace(icon_lookup, "const A=f=>BRANDS+f;")
    output.mkdir(parents=True, exist_ok=False)
    shutil.copytree(root / "website-docs/homepage/public/docs/_home/brands", output / "assets/brands")
    shutil.copyfile(root / "frontend/src/assets/img/im/feishu.svg", output / "assets/brands/feishu.svg")
    shutil.copyfile(source / "assets/logo.png", output / "assets/logo.png")
    (output / "index.html").write_text(html, encoding="utf-8")
    print(f"Built {sum(p.is_file() for p in output.rglob('*'))} public files in {output}")


if __name__ == "__main__":
    main()
