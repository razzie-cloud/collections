package app

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/razzie-cloud/collections/internal/config"
	"github.com/razzie-cloud/collections/internal/health"
	"github.com/razzie-cloud/collections/internal/model"
	"github.com/razzie-cloud/collections/internal/store"
	"github.com/razzie-cloud/collections/internal/testutil"
	"github.com/razzie-cloud/collections/internal/web"
	"github.com/razzie-cloud/collections/tests/browser"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func screenshot(t *testing.T, b *browser.Browser, name string) {
	t.Helper()
	var out struct {
		Data string `json:"data"`
	}
	if e := json.Unmarshal(b.Call("Page.captureScreenshot", map[string]any{"format": "png", "captureBeyondViewport": false}), &out); e != nil {
		t.Fatal(e)
	}
	raw, e := base64.StdEncoding.DecodeString(out.Data)
	if e != nil {
		t.Fatal(e)
	}
	dir := os.Getenv("SCREENSHOT_DIR")
	if dir == "" {
		dir = t.TempDir()
	}
	if e = os.MkdirAll(dir, 0755); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, name+".png"), raw, 0644); e != nil {
		t.Fatal(e)
	}
}
func TestBrowserCollections(t *testing.T) {
	if os.Getenv("CHROMIUM_EXECUTABLE_PATH") == "" {
		t.Skip("set CHROMIUM_EXECUTABLE_PATH")
	}
	for _, lang := range []string{"en", "hu"} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(lang+"-"+theme, func(t *testing.T) {
				s := testutil.Storage(t)
				owner := uuid.New()
				fs := []model.Field{{ID: uuid.NewString(), Label: "Device", Type: "text", Required: true}, {ID: uuid.NewString(), Label: "Measurement date", Type: "date"}, {ID: uuid.NewString(), Label: "Capacity", Type: "number"}, {ID: uuid.NewString(), Label: "Details", Type: "json"}, {ID: uuid.NewString(), Label: "Link", Type: "url"}}
				c, e := s.Create(t.Context(), owner, store.Create{RequestID: uuid.NewString(), Name: "Batteries", Fields: fs})
				if e != nil {
					t.Fatal(e)
				}
				for i, name := range []string{"Phone", "Laptop", "Tablet"} {
					_, e = s.Write(t.Context(), owner, c.ID, "", store.Write{RequestID: uuid.NewString(), SchemaRevision: 1, Values: model.Values{fs[0].ID: name, fs[1].ID: fmt.Sprintf("2025-01-0%d", i+1), fs[2].ID: []string{"79.123456", "9", "100"}[i], fs[3].ID: map[string]any{"exact": json.Number("9007199254740993"), "sensors": []any{map[string]any{"device": name, "active": true, "reading": nil}}}, fs[4].ID: "https://example.org/device"}}, false)
					if e != nil {
						t.Fatal(e)
					}
				}
				signer := newTestSigner(t, testOrigin)
				signer.admin = true
				handler, e := New(config.Config{Origin: testOrigin, LandingOrigin: "https://home.example"}, s, signer.verifier, health.New())
				if e != nil {
					t.Fatal(e)
				}
				b := browser.Start(func(req browser.Request) browser.Response {
					if !strings.HasPrefix(req.URL, testOrigin+"/") {
						t.Errorf("unexpected external request %s", req.URL)
						return browser.Response{Status: 403}
					}
					r := httptest.NewRequest(req.Method, req.URL, strings.NewReader(req.PostData))
					for k, v := range req.Headers {
						r.Header.Set(k, v)
					}
					r.Header.Set("Accept-Language", lang)
					fresh := signer
					fresh.now = time.Now().UTC().Truncate(time.Second)
					fresh.sign(r, testOrigin, owner)
					w := httptest.NewRecorder()
					handler.ServeHTTP(w, r)
					headers := map[string]string{}
					for k, v := range w.Header() {
						if len(v) > 0 && k != "Content-Type" {
							headers[k] = v[0]
						}
					}
					return browser.Response{Status: w.Code, Type: w.Header().Get("Content-Type"), Body: w.Body.Bytes(), Headers: headers}
				})
				defer b.Close()
				b.Call("Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{{"name": "prefers-color-scheme", "value": theme}}})
				b.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `window.cspErrors=[];addEventListener('securitypolicyviolation',e=>cspErrors.push(e.violatedDirective));`})
				tr := web.SelectLanguage(lang)
				prefix := `const messages=` + tr.BrowserMessages() + `;const tr=s=>messages[s]||s;const clickT=async s=>click(tr(s));`
				run := func(js string) { b.Run(prefix + js) }
				for _, width := range []int{320, 390, 768, 1440, 1920} {
					b.Viewport(width, 1000)
					b.Navigate(testOrigin + "/collections")
					run(`await wait(()=>document.body.dataset.ready==='true');
                      const rect=s=>el(s).getBoundingClientRect();
                      const account=el('.identity-copy > .account-link').getBoundingClientRect();
                      const badge=el('.identity-copy > .badge.green').getBoundingClientRect();
                      assert(badge.left>account.right&&badge.right<=innerWidth,'badge beside username');
                      assert(Math.abs(account.y+account.height/2-badge.y-badge.height/2)<1,'badge centerline');
                      const layout=rect('.app-layout'), header=rect('.topbar'), sidebar=rect('.sidebar');
                      assert(layout.left===header.left&&layout.right===header.right&&layout.width===Math.min(innerWidth,1680),'shared frame');
                      assert(header.height===78&&header.bottom===sidebar.top,'header alignment');
                      if(innerWidth>760)assert(sidebar.width===(innerWidth<=1200?190:215),'sidebar width');
                      const sections=[...document.querySelectorAll('#collections-content h2')];
                      assert(sections.map(h=>h.textContent).join('|')===[tr('Collections'),tr('Views')].join('|'),'overview headings');
                      assert(!document.querySelector('.sidebar a[href="/views/new"]'),'navigation only');
                      const create=rect('#heading-actions [data-action=add]'),view=rect('#view-actions [data-action=add]');
                      assert(create.right===view.right&&create.height===view.height,'create action alignment');
                      assert(rect('.collection-card').left===rect('h1').left,'collection alignment');
                      assert(document.documentElement.scrollWidth<=innerWidth,'collection overflow');
                      assert(el('.collection-card').textContent.includes('Batteries'),'collection link');
                      el('.collection-card').focus();`)
					screenshot(t, b, fmt.Sprintf("collections-%s-%s-%d", lang, theme, width))
					run(`await clickT('Create collection');
                      const kind=el('.schema-field select'), name=el('.schema-field input');
                      assert(!kind.disabled&&kind.value==='text','first field type must be editable');
                      for(const type of ['text','number','date','boolean','enum','url','json'])
                        assert([...kind.options].some(o=>o.value===type&&!o.disabled),'missing type '+type);
                      const a=name.getBoundingClientRect(), b=kind.getBoundingClientRect();
                      assert(a.height===b.height&&(a.top===b.top||a.left===b.left),'field controls alignment');
                      assert(el('#editor-form').scrollWidth===el('#editor-form').clientWidth,'creation overflow');`)
					screenshot(t, b, fmt.Sprintf("create-%s-%s-%d", lang, theme, width))
					b.Escape()
					run(`await clickT('Create from file');
                      const file=el('#editor input[type=file]'),dt=new DataTransfer();
                      const fetchFile=window.fetch;
                      window.fetch=(url,options)=>{window.sampleSize=options.body.get('file').size;window.fetch=fetchFile;return fetchFile(url,options);};
                      dt.items.add(new File(['Device,Capacity,Active\n'+'"Phone\nmodel",72,true\nTablet,81,false\n'.repeat(6)],'Readings.csv'));
                      file.files=dt.files;file.dispatchEvent(new Event('change',{bubbles:true}));
                      await wait(()=>!el('#editor-actions [type=submit]').disabled);
                      assert(el('#editor input[type=text]').value==='Readings','filename');
                      assert(sampleSize===new Blob(['Device,Capacity,Active\n'+'"Phone\nmodel",72,true\nTablet,81,false\n'.repeat(5)]).size,'only sample uploaded');
                      assert(document.querySelectorAll('.preview-table tbody tr').length===10,'ten logical rows');
                      assert(el('.preview-table').textContent.includes(tr('Number')),'numeric preview');
                      assert(el('#editor-form').scrollWidth===el('#editor-form').clientWidth,'file preview overflow');
                      const buttons=[...document.querySelectorAll('#heading-actions button')].map(b=>b.getBoundingClientRect());
                      assert(buttons[0].height===buttons[1].height&&(buttons[0].top===buttons[1].top||buttons[0].left===buttons[1].left),'file action alignment');`)
					screenshot(t, b, fmt.Sprintf("from-file-%s-%s-%d", lang, theme, width))
					run(`const send=XMLHttpRequest.prototype.send;
                      XMLHttpRequest.prototype.send=function(){window.pendingUpload=this;this.upload.onprogress({lengthComputable:true,loaded:40,total:100});};
                      el('#editor-actions [type=submit]').click();
                      XMLHttpRequest.prototype.send=send;
                      await new Promise(resolve=>setTimeout(resolve,250));
                      const bar=el('#editor progress'),rect=bar.getBoundingClientRect();
                      assert(bar.value===40&&rect.width>100&&rect.left>=0&&rect.right<=innerWidth,'progress alignment');`)
					screenshot(t, b, fmt.Sprintf("progress-%s-%s-%d", lang, theme, width))
					run(`pendingUpload.onabort();await wait(()=>!document.querySelector('#editor progress'));`)
					run(`const original=window.confirm;window.confirm=()=>true;await clickT('Cancel');window.confirm=original;`)
					b.Navigate(testOrigin + "/collections/" + c.ID)
					run(`await wait(()=>document.body.dataset.ready==='true');assert(document.documentElement.scrollWidth<=innerWidth,'page overflow');assert(document.querySelectorAll('tbody tr').length===3,'records loaded');const qs=[...document.querySelectorAll('.querybar input,.querybar select')].map(e=>e.getBoundingClientRect());if(innerWidth<=365)assert(qs[0].bottom<qs[1].top,'stacked query');else assert(Math.abs(qs[0].bottom-qs[1].bottom)<2,'query controls bottom alignment '+JSON.stringify(qs));assert(Math.abs(qs[0].height-qs[1].height)<2,'query controls height');if(innerWidth>600)assert(Math.abs(qs[0].bottom-el('.querybar button').getBoundingClientRect().bottom)<2,'search action alignment');assert(cspErrors.length===0,'CSP');assert([...document.images].every(i=>i.complete&&i.naturalWidth),'images');const bs=[...document.querySelectorAll('#heading-actions button')].map(e=>e.getBoundingClientRect());assert(Math.max(...bs.map(r=>r.height))-Math.min(...bs.map(r=>r.height))<1,'toolbar heights');const shield=el('.identity .icon').getBoundingClientRect(),name=el('.account-link strong').getBoundingClientRect();assert(Math.abs(shield.top+shield.height/2-name.top-name.height/2)<4,'account baseline');`)
					run(`const rect=s=>el(s).getBoundingClientRect();
                      const panel=rect('.query-panel'), table=rect('#table-container');
                      assert(table.left===panel.left&&table.right===panel.right&&panel.left===rect('h1').left,'workspace edges');
                      assert(rect('.querybar button').bottom===rect('.querybar input').bottom,'search alignment');
                      assert(el('#record-count').textContent==='3','total records');
                      for(const icon of document.querySelectorAll('.toolbar .icon,.sidebar .icon')){
                        const a=icon.getBoundingClientRect(), b=icon.parentElement.getBoundingClientRect();
                        if(a.width)assert(Math.abs(a.top+a.height/2-b.top-b.height/2)<2,'icon alignment');
                      }`)
					screenshot(t, b, fmt.Sprintf("table-%s-%s-%d", lang, theme, width))
					run(`const link=el('td[data-type=url] a');
                      assert(link.href==='https://example.org/device'&&link.target==='_blank'&&link.relList.contains('noreferrer'),'URL link');
                      link.addEventListener('click',e=>e.preventDefault(),{once:true});link.click();
                      const preview=el('.json-preview');assert(getComputedStyle(preview).color===getComputedStyle(preview.parentElement).color,'preview contrast');preview.focus();preview.click();
                      const tree=el('.json-tree'), nested=tree.querySelector('details:not([open]) summary');
                      nested.click();await wait(()=>tree.textContent.includes('true'));
                      assert(tree.textContent.includes('9007199254740993')&&!el('#editor').open,'exact JSON and independent controls');
                      assert(tree.scrollWidth===tree.clientWidth&&document.documentElement.scrollWidth<=innerWidth,'viewer fits');`)
					screenshot(t, b, fmt.Sprintf("json-%s-%s-%d", lang, theme, width))
					b.Escape()
					run(`await wait(()=>!document.querySelector('.json-viewer'));assert(document.activeElement===el('.json-preview'),'restore focus');`)
					run(`el('tbody tr').focus();el('tbody tr').dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true}));await wait(()=>document.querySelector('.record-details'));const list=el('.record-details');assert(list.scrollWidth===list.clientWidth&&list.querySelector('a')&&list.querySelector('.json-preview'),'structured record fits');`)
					screenshot(t, b, fmt.Sprintf("inspect-%s-%s-%d", lang, theme, width))
					run(`await clickT('Edit record');const box=el('#editor article').getBoundingClientRect();assert(box.left>=0&&box.right<=innerWidth,'editor fits');assert([...document.querySelectorAll('textarea')].some(n=>n.value.includes('9007199254740993')),'JSON editor is lossless');`)
					screenshot(t, b, fmt.Sprintf("record-%s-%s-%d", lang, theme, width))
					b.Escape()
					run(`await wait(()=>!el('#editor').open);await clickT('Edit schema');assert(el('#editor .schema-field select').disabled,'saved field type must stay locked');`)
					run(`const form=el('#editor-form');assert(form.scrollWidth===form.clientWidth,'schema overflow');
                      const field=el('.schema-field'), check=field.querySelector('.backfill input[type=checkbox]');
                      const value=field.querySelector('.backfill [data-value]');
                      assert(!value.getClientRects().length,'unused backfill');
                      check.click();assert(!value.disabled&&value.getClientRects().length,'backfill input');
                      check.click();window.originalConfirm=window.confirm;window.confirm=()=>true;`)
					screenshot(t, b, fmt.Sprintf("schema-%s-%s-%d", lang, theme, width))
					b.Escape()
					run(`await wait(()=>!el('#editor').open);window.confirm=window.originalConfirm;`)
				}
				// Production mutation, conflict preservation and an explicit reload.
				b.Viewport(1440, 1000)
				run(`el('tbody tr').click();await wait(()=>document.querySelector('.record-details'));await clickT('Edit record');const name=el('[data-value="` + fs[0].ID + `"]');name.value='Changed device';name.dispatchEvent(new Event('input',{bubbles:true}));`)
				p, e := s.Query(t.Context(), owner, c.ID, store.QueryRequest{SchemaRevision: 1, Query: store.Query{}})
				if e != nil {
					t.Fatal(e)
				}
				r := p.Records[0]
				r.Values[fs[0].ID] = "Concurrent device"
				_, e = s.Write(t.Context(), owner, c.ID, r.ID, store.Write{Revision: r.Revision, SchemaRevision: 1, Values: r.Values}, false)
				if e != nil {
					t.Fatal(e)
				}
				run(`await clickT('Save changes');await wait(()=>!el('#reload-editor').hidden);assert(el('#editor').open,'conflict closes draft');assert(el('[data-value="` + fs[0].ID + `"] ').value==='Changed device','draft lost');await clickT('Reload saved data');await wait(()=>el('#editor-feedback').textContent.includes(tr('Saved revisions reloaded. Review your draft before saving.')));await clickT('Save changes');await wait(()=>!el('#editor').open);await wait(()=>el('#table-container').textContent.includes('Changed device'));`)
				// A filter and numeric sort save the acceptance view, then restore it from the server.
				run(`await clickT('Filter');await clickT('Add filter');const row=el('.filter-row');row.querySelector('select').value='` + fs[2].ID + `';row.querySelector('select').dispatchEvent(new Event('change'));row.querySelectorAll('select')[1].value='lt';row.querySelector('input').value='80';await clickT('Apply filters');await wait(()=>document.querySelectorAll('tbody tr').length===2);await clickT('Sort');el('#editor select').value='` + fs[2].ID + `';document.querySelectorAll('#editor select')[1].value='asc';await clickT('Apply sort');await wait(()=>!el('#editor').open);await clickT('Save view');el('#editor input').value='Below 80%';await clickT('Save changes');await wait(()=>!el('#editor').open);await wait(()=>el('#saved-view').options.length===2);assert(el('#saved-view').value,'saved view selected');`)
				// Stable outer shell, direct URL and fresh history restoration.
				run(`window.savedHeader=el('.topbar');document.querySelector('.sidebar a').click();await wait(()=>!location.pathname.endsWith('` + c.ID + `'));assert(savedHeader===el('.topbar'),'header replaced');el('.collection-card').click();await wait(()=>location.pathname.endsWith('` + c.ID + `'));assert(savedHeader===el('.topbar'),'header replaced again');await wait(()=>document.querySelectorAll('tbody tr').length===3);`)
				run(`history.back();await wait(()=>location.pathname==='/collections'&&document.querySelector('.collection-card'));history.forward();await wait(()=>location.pathname.endsWith('` + c.ID + `')&&document.querySelectorAll('tbody tr').length===3);assert(el('#editor-form'),'history did not reinitialize editors');`)
				run(`await clickT('Import / Export');assert(el('#editor').textContent.includes(tr('CSV neutralizes formula-like text with an apostrophe. Use JSON for exact transfer.')),'export disclosure');`)
				screenshot(t, b, fmt.Sprintf("transfer-%s-%s", lang, theme))
				b.Escape()
				if lang == "en" && theme == "light" {
					run(`await clickT('Import / Export');const file=el('#editor input[type=file]'),dt=new DataTransfer();dt.items.add(new File(['Device,Measurement date,Capacity\nImported phone,2025-01-04,72\n'],'measurements.csv',{type:'text/csv'}));file.files=dt.files;file.dispatchEvent(new Event('change',{bubbles:true}));await clickT('Preview import');await wait(()=>!el('#editor-actions [type=submit]').disabled);await clickT('Append all records');await wait(()=>!el('#editor').open);await wait(()=>document.querySelectorAll('#table-container tbody tr').length===4);`)
					run(`await clickT('Edit schema');el('.schema-field input').value='Device name';el('.schema-field input').dispatchEvent(new Event('input',{bubbles:true}));await clickT('Preview changes');await wait(()=>!el('#editor-actions [type=submit]').disabled);await clickT('Apply reviewed changes');await wait(()=>!el('#editor').open);await wait(()=>document.querySelector('thead th')?.textContent==='Device name');assert(el('#saved-view').options.length===2,'rename broke saved view');`)
					run(`el('tbody tr').click();await wait(()=>document.querySelector('.record-details'));await clickT('Edit record');el('#editor-fields input[type=text]').value='Unsaved';el('#editor-fields input[type=text]').dispatchEvent(new Event('input',{bubbles:true}));document.querySelector('.sidebar a').click();await frame();assert(el('#editor').open&&el('#editor-fields input[type=text]').value==='Unsaved','navigation lost draft');history.back();await new Promise(r=>setTimeout(r,150));assert(location.pathname.endsWith('` + c.ID + `')&&el('#editor').open&&el('#editor-fields input[type=text]').value==='Unsaved','history lost draft');`)
					run(`window.confirm=()=>true;await clickT('Cancel');document.querySelector('.sidebar a').click();await wait(()=>location.pathname==='/collections');await clickT('Create collection');el('#editor-fields > label input').value='Battery workflow';const field=el('.schema-field');field.querySelector('input').value='Active';
                      const kind=field.querySelector('select');
                      kind.value='boolean';kind.dispatchEvent(new Event('change'));
                      await clickT('Add field');const second=document.querySelectorAll('.schema-field')[1];second.querySelector('input').value='Measured';second.querySelector('select').value='date';second.querySelector('select').dispatchEvent(new Event('change'));await clickT('Add field');const third=document.querySelectorAll('.schema-field')[2];third.querySelector('input').value='Capacity';third.querySelector('select').value='number';third.querySelector('select').dispatchEvent(new Event('change'));await clickT('Create collection');await wait(()=>!el('#editor').open&&el('h1').textContent==='Battery workflow');await clickT('Add record');const boxes=[...document.querySelectorAll('#editor-fields section')];const active=boxes[0].querySelector('select[data-value]');
                      assert(active&&active.options.length===2,'first field saved as boolean');
                      active.value='false';for(const [i,value] of [[1,'2025-01-01'],[2,'79.123456']]){boxes[i].querySelector('input[type=checkbox]').click();boxes[i].querySelector('[data-value]').value=value;}await clickT('Save changes');await wait(()=>!el('#editor').open);await wait(()=>document.querySelectorAll('tbody tr').length===1);assert(el('tbody').textContent.includes('79.123456'),'decimal rounded on creation');`)
				}
				run(`document.querySelector('.sidebar a').click();await wait(()=>location.pathname==='/collections');
                  await clickT('Create from file');
                  const file=el('#editor input[type=file]'),dt=new DataTransfer();
                  const invalid=new DataTransfer();
                  invalid.items.add(new File(['Name,Price\nIncomplete\n'],'Invalid.csv'));
                  file.files=invalid.files;file.dispatchEvent(new Event('change',{bubbles:true}));
                  await wait(()=>el('#editor-fields').textContent.includes(tr('This CSV row is malformed.')));
                  assert(el('#editor-actions [type=submit]').disabled,'invalid preview enabled creation');
                  dt.items.add(new File(['['+Array(1001).fill('{"Product":"Lamp","Price":12.50}').join(',')+']'],'Products.json'));
                  file.files=dt.files;file.dispatchEvent(new Event('change',{bubbles:true}));
                  await wait(()=>!el('#editor-actions [type=submit]').disabled);
                  el('#editor input[type=text]').value='Stock';
                  el('#editor-actions [type=submit]').click();
                  assert(el('#editor progress'),'upload progress');
                  await wait(()=>el('h1').textContent==='Stock'&&document.querySelector('#table-container tbody'));
                  assert(el('#record-count').textContent==='1001','full file imported');assert(el('#table-container').textContent.includes('Lamp')&&el('#table-container').textContent.includes('12.50'),'file records');`)
				run(`assert(cspErrors.length===0,'CSP after edits');`)
				b.AssertNoErrors()
			})
		}
	}
}
