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
    import base64, subprocess
    png=page.screenshot()
    mp4=subprocess.check_output(['ffmpeg','-loglevel','error','-f','lavfi','-i','color=green:s=64x64:d=0.2','-c:v','libx264','-movflags','frag_keyframe+empty_moov','-f','mp4','pipe:1'])
    media=[dict(name=name,type=mime,size=len(data),data='data:'+mime+';base64,'+base64.b64encode(data).decode())
           for name,mime,data in [('test.png','image/png',png),('demo.mp4','video/mp4',mp4)]]
    for files,authorized,partial,expected in [
        (media[:1],True,False,1),(media[1:],True,False,1),
        (media,True,False,1),(media,False,False,0),(media,True,True,0)
    ]:
        page.goto(link)
        page.evaluate("""([allowed,partial])=>{
          window.chrome={runtime:{sendMessage:async()=>allowed}}
          const delay=window.setTimeout
          window.setTimeout=fn=>delay(fn,5)
          document.querySelector('#start').addEventListener('click',()=>{
            const input=document.createElement('input')
            input.type='file'
            input.accept='image/*,video/*'
            input.multiple=true
            const d=document.querySelector('[role=dialog]')
            d.append(input)
            input.onchange=()=>{
              for(const file of input.files){
                if(partial && file.type==='video/mp4') continue
                const preview=document.createElement(file.type==='video/mp4'?'video':'img')
                preview.src=URL.createObjectURL(file)
                d.append(preview)
              }
            }
          })
        }""",[authorized,partial])
        result=page.evaluate('files=>('+source+')("'+link+'","Shop","Xin chào",files,"ticket")',files)
        assert page.evaluate('clicks')==expected,(expected,result)
        print(result)
    browser.close()
