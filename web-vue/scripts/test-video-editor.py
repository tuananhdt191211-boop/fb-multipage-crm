"""Playwright regression for the built app. No external requests, posting or paid calls."""
from pathlib import Path
import os,json,subprocess,tempfile
from urllib.parse import urlparse
from playwright.sync_api import sync_playwright

root=Path(__file__).resolve().parents[1]/'dist'
base='https://fb-multipage-crm.pages.dev'
user=dict(id=2,full_name='Demo',system_role='customer')
tenant=dict(workspace_id=2,is_owner=True,viewing=False,features=['posts','pages'])
jobs=[]
files=[dict(id=i,kind='upload',status='ready',file_name=f'Scene {i}',duration_ms=3000,has_audio=False,url=base+f'/{i}.webm') for i in (1,2)]
parts=[dict(clip_id=i,start=0,end=2,speed=1,mute=False,text='Cảnh '+str(i),text_pos='bottom') for i in (1,2)]
def serve(route):
    req=route.request
    path=urlparse(req.url).path
    if req.url.startswith(base+'/') and not path.startswith('/api/'):
        if path.endswith('.webm'):
            raw=clip.read_bytes()
            start=int((req.headers.get('range') or 'bytes=0-').split('=')[1].split('-')[0])
            return route.fulfill(status=206,body=raw[start:],content_type='video/webm',headers={'Accept-Ranges':'bytes','Content-Range':f'bytes {start}-{len(raw)-1}/{len(raw)}'})
        f=root/path.lstrip('/')
        return route.fulfill(path=f if f.is_file() else root/'index.html')
    data={}
    if path.endswith('/auth/me'): data=dict(user=user,tenant=tenant)
    if path.endswith('/videos'): data=dict(clips=files,projects=[],batches=[],pages=[],max_seconds=180,ai_ready=True,tts_ready=True,ffmpeg_ready=True,storage_ready=True)
    if path.endswith('/ai-edit'):
        if not req.post_data_json.get('batch'):assert req.post_data_json['transcript']
        data=dict(plan=dict(id='test',status='ready',title='Test',clips=parts,script='Lời kiểm thử',summary='',cut_silence=False))
    if path.endswith('/projects'):
        jobs.append(req.post_data_json)
        data=dict(message='OK')
    route.fulfill(status=200,json=data,headers={'Access-Control-Allow-Origin':base,'Access-Control-Allow-Headers':'*','Access-Control-Allow-Credentials':'true'})
with tempfile.TemporaryDirectory() as tmp,sync_playwright() as pw:
    clip=Path(tmp)/'test.webm'
    subprocess.run(['ffmpeg','-loglevel','error','-f','lavfi','-i','testsrc2=s=240x360:r=30:d=3','-an','-c:v','libvpx','-deadline','realtime',str(clip)],check=True)
    browser=pw.chromium.launch(executable_path=os.getenv('CHROME_BIN'),args=['--no-sandbox','--no-zygote','--single-process','--disable-gpu'])
    ctx=browser.new_context(viewport=dict(width=1400,height=980))
    ctx.route('**/*',serve)
    page=ctx.new_page()
    errors=[]
    page.on('pageerror',lambda e:errors.append(str(e)))
    page.set_default_timeout(6500)
    page.add_init_script('localStorage.setItem("access_token","test");localStorage.setItem("auth_user",'+json.dumps(json.dumps(user))+');localStorage.setItem("auth_tenant",'+json.dumps(json.dumps(tenant))+')')
    page.goto(base+'/video-studio')
    test=page.get_by_test_id
    test('add-part').first.click()
    test('timeline').wait_for()
    page.wait_for_function("document.querySelector('.screen video')?.readyState>=2")
    page.locator('.settings textarea').fill('Thử phụ đề')
    page.locator('.settings select').last.select_option('2')
    page.locator('.scrub').evaluate("s=>{s.value=15;s.dispatchEvent(new Event('input'))}")
    test('split').click()
    assert page.locator('.segment').count()==2
    assert float(test('trim-start').input_value())==1
    test('undo').click()
    assert page.locator('.segment').count()==1
    test('redo').click()
    assert page.locator('.segment').count()==2
    page.locator('.segment').first.click()
    test('timeline-play').click()
    page.wait_for_function("document.querySelectorAll('.segment')[1]?.getAttribute('aria-pressed')==='true'")
    with page.expect_download() as dl:
        page.locator('.settings button').last.click()
    assert '00:00:00,500' in dl.value.path().read_text()
    test('variants').click()
    page.wait_for_function("document.querySelector('[data-testid=variants]').textContent.includes('(0)')")
    assert len(jobs)==4 and {j['spec']['ratio'] for j in jobs}=={'9:16','4:5','1:1','16:9'}
    assert all(j['post_mode']=='none' and not j['page_ids'] and len(j['overlays'])==2 for j in jobs)
    page.on('dialog',lambda d:d.accept())
    test('transcript').check()
    test('auto-edit').click()
    page.wait_for_function("document.querySelector('[data-testid=voice-script]').value==='Lời kiểm thử'")
    if os.getenv('STUDIO_SCREENSHOT'):test('timeline').screenshot(path=os.getenv('STUDIO_SCREENSHOT'))
    page.set_viewport_size(dict(width=390,height=844))
    assert page.evaluate("document.documentElement.scrollWidth<=innerWidth"),page.evaluate('document.documentElement.scrollWidth')
    test('tab-batch').click()
    test('batch-plan').click()
    test('batch-inspect').locator('summary').click()
    test('batch-inspect').locator('select').last.select_option('open')
    assert not errors,errors
    print('PASS timeline, split at 2x, undo/redo, playback, SRT, four render-only formats, AI plan, responsive layout and batch edits')
    browser.close()
