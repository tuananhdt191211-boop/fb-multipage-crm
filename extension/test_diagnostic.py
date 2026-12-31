"""Drive the packed diagnostic page offline with simulated tabs and scoped receipts."""
import asyncio
import json
import os
from playwright.async_api import async_playwright
from test_local import base, bundle, serve, urls

async def main():
    async with async_playwright() as pw:
        browser=await pw.chromium.launch(executable_path=os.getenv('CHROME_BIN'),args=['--no-sandbox','--no-zygote','--single-process','--disable-gpu'])
        ctx=await browser.new_context()
        await ctx.route('**/*',serve)
        tabs=[]
        for i,url in enumerate(urls[:2]):
            tab=await ctx.new_page()
            await tab.goto(url)
            await tab.evaluate("""([name,receipt])=>{
              const nav=document.createElement('nav')
              nav.innerHTML='<a><strong></strong><time datetime="2020-01-01T00:00:00Z">old</time></a>'
              nav.querySelector('strong').textContent=name
              nav.querySelector('a').href=location.href
              document.body.append(nav)
              const log=document.querySelector('[role=log]')
              log.innerHTML='<div role="row"><span>Previous</span><div role="status">Seen</div></div>'
              document.querySelector('button').addEventListener('click',()=>{
                const row=document.createElement('div')
                row.role='row'
                row.innerHTML='<span></span><div role="status"></div>'
                row.firstChild.textContent=window.sent
                row.lastChild.textContent=receipt
                log.append(row)
              })
            }""",[['Lan','Đức'][i],['Delivered','Đã gửi'][i]])
            tabs.append(tab)
        panel=await ctx.new_page()
        panel.set_default_timeout(22000)
        async def execute(target,source,args):
            i=target['tabId']
            doc='doc'+str(i)
            if len(args)>1 and args[1]!='start':
                assert target['documentIds']==[doc]
            result=await tabs[i].evaluate('args=>('+source+')(...args)',args)
            return [dict(documentId=doc,result=result)]
        await panel.expose_function('runInTab',execute)
        await panel.add_init_script("""const store={}
          Object.assign(window.chrome ||= {},{
            runtime:{getManifest:()=>({version:'3.2.0'})},
            permissions:{request:async()=>window.allowed},
            tabs:{query:async()=>window.tabs,create:async opts=>tabs.find(t=>t.url===opts.url),get:async id=>tabs[id]},
            storage:{local:{get:async k=>({[k]:store[k]}),set:async o=>Object.assign(store,o),remove:async k=>delete store[k]}},
            scripting:{executeScript:({target,func,args})=>runInTab(target,func.toString(),args)}
          })""")
        await panel.goto(base+'diagnose.html')
        await panel.evaluate('urls=>window.tabs=urls.map((url,id)=>({id,url,status:"complete"}))',urls[:2])
        async def report():
            await panel.wait_for_selector('#save:enabled')
            return json.loads(await panel.locator('#json').text_content())
        async def dialog(d):
            await d.accept()
        panel.on('dialog',dialog)
        await panel.click('#scan')
        assert (await report())['scan']=='permission_denied'
        await panel.evaluate('window.allowed=true')
        await panel.click('#scan')
        before=await report()
        assert before['page']['over24']==before['personal']['over24']==1
        assert [await t.evaluate('clicks') for t in tabs]==[0,0]
        await panel.fill('#page .expected','5')
        assert (await report())['page']['difference']==4
        for ch,status in [('personal','delivered'),('page','sent')]:
            card=panel.locator('#'+ch)
            assert await card.locator('.send').is_disabled()
            await card.locator('select').select_option('0')
            assert await card.locator('.send').is_disabled()
            await card.locator('.consent').check()
            await card.locator('.send').click()
            state=(await report())[ch]['test']
            assert state['clicked'] and state['receipt']==status,state
            assert await card.locator('.send').is_disabled()
        await tabs[1].evaluate("document.querySelector('[role=log]').lastChild.lastChild.textContent='Đã xem'")
        await panel.click('#page .refresh')
        assert (await report())['page']['test']['receipt']=='seen'
        await panel.check('#personal .confirmation input')
        async with panel.expect_download() as pending:
            await panel.click('#save')
        raw=(await (await pending.value).path()).read_text()
        assert json.loads(raw)['personal']['test']['recipientConfirmed']
        for secret in ['Lan','Đức','http','facebook.com','Tin kiểm tra','asset_id','doc0','inbox-attempt']:
            assert secret not in raw,secret
        assert [await t.evaluate('clicks') for t in tabs]==[1,1]
        await browser.close()
        print('Diagnostic ZIP OK: permission, two channels, scan only, consent, receipt isolation, refresh, private JSON.')

asyncio.run(main())
