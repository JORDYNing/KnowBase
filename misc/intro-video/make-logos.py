"""Copy the current Gamelib wordmark used by the product homepage.

The animation uses CSS filters to show it in white on dark scenes.
"""
from pathlib import Path
from shutil import copyfile

here = Path(__file__).resolve().parent
source = here.parents[1] / "website-docs/homepage/public/docs/_home/brand/gamelib.png"
copyfile(source, here / "assets/logo.png")
