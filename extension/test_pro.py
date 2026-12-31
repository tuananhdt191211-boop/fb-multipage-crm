"""Exercise built website, extension bridge and panel without connecting to Meta."""
import os
import json
from pathlib import Path
from urllib.parse import urlparse
from zipfile import ZipFile
from playwright.sync_api import sync_playwright

root=Path(__file__).resolve().parents[1]/'web-vue/dist'
zipfile=ZipFile(root/'PagePilot-Facebook.zip')
base='https://fb-multipage-crm.pages.dev'
user={'id':2,'full_name':'Demo','system_role':'customer'}
tenant={'workspace_id':2,'is_owner':True,'viewing':False,'features':['broadcasts','inbox','pages']}
sent=[]
def serve(route):
    u=route.request.url
    p=urlparse(u).path
    if u.startswith(base):
        f=root/p.lstrip('/')
        return route.fulfill(path=f if f.is_file() else root/'index.html')
    if u.startswith('https://panel.test/'):
        return route.fulfill(body=zipfile.read(p[1:]),content_type={'js':'text/javascript','css':'text/css','html':'text/html'}[p.split('.')[-1]])
    data={}
    if p.endswith('/auth/me'):data={'user':user,'tenant':tenant}
    if p.endswith('/pages'):data={'pages':[{'page_id':'11','name':'Shop'}]}
    if p.endswith('/broadcasts/pro'):
        if route.request.method=='POST':
            sent.append(route.request.post_data_json)
            data=dict(id=100,count=1)
        else:
            data=dict(marketing_ready=False,contacts=[dict(id=i+1,name=n,reason=r,lead='follow_up',unread=1,last='2026-12-31T08:45:00Z') for i,(n,r) in enumerate([('Lan','reply'),('An','reply'),('Vy','expired'),('Kim','paid')])])
    route.fulfill(status=200,json=data,headers={'Access-Control-Allow-Origin':base,'Access-Control-Allow-Headers':'*','Access-Control-Allow-Credentials':'true'})
with sync_playwright() as pw:
    browser=pw.chromium.launch(executable_path=os.getenv('CHROME_BIN'),args=['--no-sandbox','--no-zygote','--single-process','--disable-gpu'])
    context=browser.new_context(viewport={'width':390,'height':850})
    context.route('**/*',serve)
    page=context.new_page()
    panel=context.new_page()
    errors=[]
    context.on('pageerror',lambda e:errors.append(str(e)))
    context.set_default_timeout(4500)
    page.add_init_script('localStorage.setItem("access_token","test");localStorage.setItem("auth_user",'+json.dumps(json.dumps(user))+');localStorage.setItem("auth_tenant",'+json.dumps(json.dumps(tenant))+')')
    page.add_init_script("window.listeners=[];window.chrome={runtime:{id:'test',getURL:f=>f,onMessage:{addListener:f=>listeners.push(f)}}};"+zipfile.read('bridge.js').decode())
    page.goto(base+'/inbox-pro')
    page.wait_for_selector('[data-pp-id="1"]')
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    page.check('[data-pp-id="2"] input')
    assert page.is_disabled('[data-pp-id="3"] input')
    panel.add_init_script("""window.chrome={tabs:{onRemoved:{addListener(){}},onUpdated:{addListener(){}},query:async()=>[{id:2}],sendMessage:async(id,request)=>{window.last=request;return window.response}}}""")
    panel.goto('https://panel.test/panel.html')
    def relay(msg):
        return page.evaluate("""msg=>new Promise(resolve=>listeners[1](msg,{id:'test',url:'panel.html'},resolve))""",msg)
    data=relay({'type':'inbox-pro'})
    panel.evaluate('data=>window.response=data',data)
    panel.click('#read')
    panel.fill('#q','Lan')
    panel.click('#all')
    panel.click('#draftTab')
    panel.select_option('#templates',index=1)
    assert 'Lan' in panel.inner_text('#preview')
    panel.click('#apply')
    job=panel.evaluate('window.last')
    assert not relay({**job,'page':'wrong'})
    assert relay(job)=={'prepared':1}
    assert not page.is_checked('[data-pp-id="2"] input')
    assert page.is_checked('[data-pp-id="1"] input')
    page.fill('section:last-child input[maxlength="100"]','Test')
    assert 'Lan' in page.inner_text('.preview')
    page.once('dialog',lambda d:d.dismiss())
    page.click('.primary')
    assert not sent
    page.once('dialog',lambda d:d.accept())
    page.click('.primary')
    page.wait_for_selector('[role=status].success')
    assert len(sent)==1 and sent[0]['ids']==[1]
    page.select_option('[data-pp-mode]','paid')
    assert page.is_disabled('[data-pp-id="4"] input')
    assert not errors,errors
    print('Inbox Pro panel, recipient selection, cancellation, queue and missing marketing configuration passed')
    browser.close()
