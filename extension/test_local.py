"""Real isolated browser documents with stub Chrome transport and no external network."""
import os
from pathlib import Path
from zipfile import ZipFile
import asyncio
from playwright.async_api import async_playwright

bundle = ZipFile(Path(__file__).resolve().parents[1]/'web-vue/public/PagePilot-Facebook.zip')
urls = [
    'https://www.facebook.com/messages/e2ee/t/123/',
    'https://business.facebook.com/latest/inbox/all?asset_id=15&selected_item_id=24',
    'https://www.messenger.com/t/123',
    'https://www.messenger.com/t/456',
    'https://www.messenger.com/t/789',
    'https://www.facebook.com/messages/t/999',
    'https://www.facebook.com/messages/t/333',
]
base='https://local.test/'
async def serve(route):
    url=route.request.url
    if url.startswith(base):
        return await route.fulfill(body=bundle.read(url[len(base):]),content_type='text/html' if url.endswith('html') else 'text/javascript' if url.endswith('js') else 'text/css')
    if url not in urls:
        return await route.abort()
    index=urls.index(url)
    name=['Lan','Đức','Lan','Draft','Blocked','Changed','Locked'][index]
    editor='<textarea aria-label="Message"></textarea>' if index==1 else '<div role="textbox" contenteditable="true"></div>'
    return await route.fulfill(content_type='text/html',body=f'''<meta charset="utf-8">
    <main><header><h2>{name}</h2></header><div role="log">3 ngày trước</div>
    <div>{editor}<button aria-label="Gửi" onclick="window.clicks++;const b=document.querySelector('textarea,[role=textbox]');window.sent=b.value??b.innerText;b.value='';b.innerText=''">Send</button></div>
    </main><script>window.clicks=0</script>''')

async def main(pw):
    browser=await pw.chromium.launch(executable_path=os.getenv('CHROME_BIN'),args=['--no-sandbox','--no-zygote','--single-process','--disable-gpu'])
    context=await browser.new_context()
    await context.route('**/*',serve)
    tabs=[]
    for url in urls:
        tab=await context.new_page()
        await tab.goto(url)
        tabs.append(tab)
    await tabs[3].locator('[role=textbox]').fill('Dữ liệu cũ')
    await tabs[4].evaluate("document.body.insertAdjacentHTML('beforeend','<div role=alert>You cannot send messages</div>')")
    await tabs[6].evaluate("document.querySelector('button').disabled=true")
    panel=await context.new_page()
    panel.set_default_timeout(8000)
    async def execute(target,source,args):
        ident=target['tabId']
        doc='doc'+str(ident)
        if len(args)>1:
            assert target['documentIds']==[doc]
        return [dict(documentId=doc,result=await tabs[ident].evaluate('args=>('+source+')(...args)',args))]
    await panel.expose_function('runInTab',execute)
    await panel.add_init_script('''const store={}
      Object.assign(window.chrome ||= {},{
        permissions:{request:async()=>true},
        tabs:{query:async()=>window.tabs},
        storage:{local:{get:async k=>({[k]:store[k]}),set:async o=>Object.assign(store,o),remove:async k=>delete store[k]}},
        scripting:{executeScript:({target,func,args})=>runInTab(target,func.toString(),args)}
      })''')
    await panel.goto(base+'local.html')
    await panel.evaluate('urls=>window.tabs=urls.map((url,id)=>({id,url,status:"complete"}))',urls)
    async def scan():
        await panel.click('#read')
        await panel.wait_for_selector('#read:enabled')
        assert await panel.inner_text('#total')=='6',await panel.inner_text('body')
    async def approve():
        assert await panel.is_disabled('#run')
        await panel.check('#consent')
        await panel.click('#run')
        await panel.wait_for_selector('#read:enabled')
    await scan()
    checks=panel.locator('#rows input')
    assert await checks.nth(2).is_disabled() and await checks.nth(3).is_disabled()
    await checks.nth(0).check()
    await checks.nth(1).check()
    await panel.fill('#text','Chào {{full_name}}')
    assert 'Chào Đức' in await panel.inner_text('#preview')
    await approve()
    assert await panel.inner_text('#clicked')=='2',await panel.inner_text('body')
    assert await tabs[0].evaluate('sent')=='Chào Lan'
    assert await tabs[1].evaluate('sent')=='Chào Đức'
    await scan()
    assert await checks.nth(0).is_disabled() and await checks.nth(1).is_disabled()
    await checks.nth(4).check()
    await checks.nth(5).check()
    await tabs[5].evaluate("document.querySelector('h2').textContent='Someone else'")
    await approve()
    assert await checks.nth(5).is_checked() and 'Người nhận đã đổi' in await panel.inner_text('#rows')
    await approve()
    assert 'Không có nút' in await panel.inner_text('#rows')
    assert [await t.evaluate('clicks') for t in tabs]==[1,1,0,0,0,0,0]
    assert await tabs[3].inner_text('[role=textbox]')=='Dữ liệu cũ'
    await browser.close()
    print('Standalone ZIP OK: consent, personal, Page, duplicate, warning, draft, changed recipient, queue stop, locked control.')

async def run():
    async with async_playwright() as pw:
        await main(pw)

asyncio.run(run())
