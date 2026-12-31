"""Exercise packaged planner using mocked Chrome storage, permissions and alarms."""
import os
from pathlib import Path
from zipfile import ZipFile
from playwright.sync_api import sync_playwright

root = Path(__file__).resolve().parent
archive = ZipFile(root.parent / 'web-vue/public/PagePilot-Facebook.zip')
for filename in archive.namelist():
    assert archive.read(filename) == (root / filename).read_bytes()

with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=os.getenv('CHROME_BIN'),
        args=['--no-sandbox', '--no-zygote', '--single-process', '--disable-gpu'])
    page = browser.new_page()
    page.set_default_timeout(4000)
    errors = []
    page.on('pageerror', lambda error: errors.append(str(error)))
    page.route('https://planner.test/**', lambda r:r.fulfill(
        body=archive.read(r.request.url.split('/')[-1].split('#')[0]),
        content_type={'html':'text/html','js':'text/javascript','mjs':'text/javascript','css':'text/css'}
        [r.request.url.split('#')[0].split('.')[-1]]))
    page.route('https://media.test/**', lambda r:r.fulfill(
        body=b'fakepng', content_type='image/png',headers={'Access-Control-Allow-Origin':'*'}))
    page.add_init_script("""
        const data={groups:[{name:'One',url:'https://www.facebook.com/groups/one/'}],
          'import-test':{label:'AI',text:'Sample',posts:'["Sample","Two"]',image:'https://media.test/a.png'}}
        let changed
        window.chrome={storage:{
          onChanged:{addListener:fn=>changed=fn},
          session:{get:async()=>data,remove:async key=>delete data[key]},
          local:{setAccessLevel:async()=>{},get:async()=>structuredClone(data),
            set:async obj=>{Object.assign(data,obj);changed({plan:{newValue:data.plan}},'local')}}
        },permissions:{request:async()=>true},alarms:{create:async(name,opts)=>window.alarm=opts}}
        window.snapshot=()=>data
    """)
    page.goto('https://planner.test/planner.html#import-test')
    page.select_option('#templates','1')
    assert page.input_value('#text')=='Two'
    page.click('#assets button')
    page.wait_for_selector('#preview small')
    page.fill('#identity','Shop')
    page.check('#group0')
    page.click('#form details summary')
    page.fill('#newName','Two')
    page.fill('#newLink','https://facebook.com/groups/second')
    page.click('#add')
    assert page.locator('#review li').count()==2
    page.once('dialog',lambda d:d.dismiss())
    page.click('#approve')
    assert page.evaluate('!snapshot().plan')
    page.once('dialog',lambda d:d.accept())
    page.click('#approve')
    page.wait_for_selector('#history li')
    plan=page.evaluate('snapshot().plan')
    assert len(plan['jobs'])==2 and plan['jobs'][1]['at']-plan['jobs'][0]['at']==900000
    assert page.evaluate('window.alarm.when===snapshot().plan.jobs[0].at')
    assert plan['text']=='Two' and plan['media']==['PagePilot.png']
    page.click('#toggle')
    page.wait_for_function("snapshot().plan.state==='paused'")
    page.click('#toggle')
    page.wait_for_function("snapshot().plan.state==='active'")
    assert not errors,errors
    browser.close()
    print('Planner ZIP OK')
