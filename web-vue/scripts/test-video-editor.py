"""Playwright regression for the built app. No external requests, posting or paid calls."""
from pathlib import Path
import os,json,subprocess,tempfile
from urllib.parse import urlparse
from playwright.sync_api import sync_playwright

root=Path(__file__).resolve().parents[1]/'dist'
base='https://fb-multipage-crm.pages.dev'
user=dict(id=2,full_name='Demo',system_role='customer')
tenant=dict(workspace_id=2,is_owner=True,viewing=False,features=['posts','pages','agents'])
jobs=[]
plans=[]
configs=[]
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
    if path.endswith('/ai/config'):
        if req.method=='POST':configs.append(req.post_data_json)
        data=dict(provider='custom',model='text',api_keys='mock',base_url='https://ai.example.test/v1',profiles={},message='Saved')
    if path.endswith('/storefront/sites'): data=dict(sites=[dict(id=1,is_published=True,name='Shop')])
    if path.endswith('/agents/social-video'):
        data=dict(plan=dict(revision=0),targets=[],product_ids=[],runs=[],deliveries=[],pages=[dict(page_id='111',name='Demo Page')],youtube={},tiktok={},agent_enabled=True,publish_available=True,media_available=True,studio_languages=[],tts_available=True,mac_online=True,omnivoice_available=True,daily_limit=3)
    if path.endswith('/social-video/plan') and req.method=='PUT':
        plans.append(req.post_data_json)
    if path.endswith('/videos'): data=dict(clips=files,projects=[],batches=[],pages=[],max_seconds=180,ai_ready=True,tts_ready=True,mac_online=True,omnivoice_ready=True,ffmpeg_ready=True,storage_ready=True)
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
    test('manual-source').select_option('omni-male')
    test('manual-source').select_option('mac-male')
    test('manual-language').select_option('es')
    assert test('generate-voice').is_enabled()
    test('tab-batch').click()
    test('batch-plan').click()
    test('batch-inspect').locator('summary').click()
    test('batch-inspect').locator('select').last.select_option('open')
    page.goto(base+'/agents/social-video#mac')
    test('mac-pair').wait_for()
    assert page.locator('#mac a').get_attribute('href')=='/PagePilot-Mac.zip'
    test('studio-mode').check()
    test('studio-language').nth(1).check()
    test('studio-source').select_option('omni-female')
    test('studio-source').select_option('mac-female')
    test('studio-voice').check()
    page.get_by_label('Demo Page').check()
    consent=page.get_by_label('Tôi có quyền')
    consent.check()
    test('studio-language').nth(2).check()
    assert not consent.is_checked()
    consent.check()
    page.get_by_role('button',name='Duyệt và bật Autopilot').click()
    page.get_by_text('Đã duyệt kế hoạch.',exact=False).first.wait_for()
    assert len(plans)==1 and plans[0]['studio_languages']==['vi','en','fr'] and plans[0]['studio_voice']=='mac-female' and plans[0]['studio_narration'] and not plans[0]['generative']
    assert not page.get_by_text('Cấu hình dịch vụ giọng đọc').count()
    user['system_role']='admin'
    page.add_init_script('localStorage.setItem("auth_user",'+json.dumps(json.dumps(user))+')')
    page.reload()
    test('studio-mode').check()
    page.get_by_text('Cấu hình dịch vụ giọng đọc').click()
    page.wait_for_function("() => Array.from(document.querySelectorAll('input')).some(x=>x.value==='text')")
    page.get_by_label('Model giọng đọc').fill('voice-test')
    page.get_by_label('Mã giọng đa ngôn ngữ').fill('voice-id')
    page.get_by_role('button',name='Lưu cấu hình',exact=True).click()
    page.get_by_text('Saved',exact=True).wait_for()
    assert configs[0]['tts_model']=='voice-test' and configs[0]['tts_voice']=='voice-id'
    print('PASS Studio schedule, language selection, voice and renewed consent')
    assert not errors,errors
    print('PASS timeline, split at 2x, undo/redo, playback, SRT, four render-only formats, AI plan, responsive layout and batch edits')
    browser.close()
