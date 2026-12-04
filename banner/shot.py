import sys
sys.path.insert(0, "/home/hatch/.local/lib/python3.12/site-packages")
from playwright.sync_api import sync_playwright
with sync_playwright() as p:
    b = p.chromium.launch(args=["--no-sandbox"])
    pg = b.new_page(viewport={"width":1600,"height":1150}, device_scale_factor=2)
    pg.goto("file:///home/hatch/workspace/pizarra-turso/banner/flow.html")
    pg.wait_for_timeout(800)
    pg.screenshot(path="/home/hatch/workspace/pizarra-turso/banner/flow.png")
    b.close()
print("ok")
