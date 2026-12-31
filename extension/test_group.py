"""Run with Playwright and Chromium. All Facebook requests are intercepted locally."""
import os
from pathlib import Path
from playwright.sync_api import sync_playwright

link = 'https://www.facebook.com/groups/123/'
source = Path(__file__).with_name('post.mjs').read_text().replace('export ', '', 1)
fixture = """
<meta charset="utf-8">
<button id="start">Viết gì đó...</button>
<script>
let clicks=0
document.querySelector('#start').onclick=()=>{
 const d=document.createElement('div')
 d.setAttribute('role','dialog')
 d.innerHTML='<h2>Tạo bài viết</h2><strong>Shop</strong><div role="textbox" contenteditable="true"></div><button id="post">Đăng</button>'
 document.body.append(d)
 document.querySelector('#post').onclick=()=>clicks++
}
</script>
"""
with sync_playwright() as pw:
    browser=pw.chromium.launch(executable_path=os.getenv('CHROME_BIN'),args=['--no-sandbox','--no-zygote','--single-process','--disable-gpu'])
    page=browser.new_page()
    page.route('**/*',lambda r:r.fulfill(body=fixture,content_type='text/html'))
    for mutate,expected in [
        ('',1),
        ('document.querySelector("strong").innerText="Other"',0),
        ('document.querySelector("[contenteditable]").innerText="draft"',0),
        ('document.querySelector("#post").disabled=true',0),
        ('history.pushState({}, "", "/groups/987/")',0),
        ('document.querySelector("#post").after(document.querySelector("#post").cloneNode(true))',0),
    ]:
        page.goto(link)
        page.evaluate('''() => {
          const delay=window.setTimeout
          window.setTimeout=fn=>delay(fn,0)
          document.querySelector('#start').addEventListener('click',()=>{'''+mutate+'})}')
        result=page.evaluate('('+source+')("'+link+'","Shop","Xin chào")')
        assert page.evaluate('clicks')==expected, result
        print(result)
    browser.close()
