package app

import (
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
	"strings"
	"testing"
	"time"
)

func TestBrowserRelationalViews(t *testing.T) {
	if os.Getenv("CHROMIUM_EXECUTABLE_PATH") == "" {
		t.Skip("set CHROMIUM_EXECUTABLE_PATH")
	}
	for _, lang := range []string{"en", "hu"} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(lang+theme, func(t *testing.T) {
				s := testutil.Storage(t)
				o := uuid.New()
				f := model.Field{ID: uuid.NewString(), Label: "Customer", Type: "text"}
				a, e := s.Create(t.Context(), o, store.Create{Name: "Orders", RequestID: uuid.NewString(), Fields: []model.Field{f}})
				if e != nil {
					t.Fatal(e)
				}
				g := model.Field{ID: uuid.NewString(), Label: "Name", Type: "text"}
				c, e := s.Create(t.Context(), o, store.Create{Name: "Customers", RequestID: uuid.NewString(), Fields: []model.Field{g}})
				if e != nil {
					t.Fatal(e)
				}
				for _, value := range []string{"Alice", "Unmatched"} {
					if _, e = s.Write(t.Context(), o, a.ID, "", store.Write{RequestID: uuid.NewString(), SchemaRevision: 1, Values: model.Values{f.ID: value}}, false); e != nil {
						t.Fatal(e)
					}
				}
				if _, e = s.Write(t.Context(), o, c.ID, "", store.Write{RequestID: uuid.NewString(), SchemaRevision: 1, Values: model.Values{g.ID: "Alice"}}, false); e != nil {
					t.Fatal(e)
				}
				d := store.Definition{Primary: a.ID, Joins: []store.Join{{Type: "left", Collection: c.ID, Left: a.ID + "." + f.ID, Right: c.ID + "." + g.ID}}, Columns: []store.ViewColumn{{Field: a.ID + "." + f.ID, Label: "Order customer"}, {Field: c.ID + "." + g.ID, Label: "Customer name"}}, Query: store.Query{Filters: []store.Filter{}}}
				v, e := s.WriteRelational(t.Context(), o, "", store.ViewInput{Name: "Order overview", Definition: d, Schemas: map[string]int64{a.ID: 1, c.ID: 1}}, false)
				if e != nil {
					t.Fatal(e)
				}
				signer := newTestSigner(t, testOrigin)
				handler, e := New(config.Config{Origin: testOrigin, LandingOrigin: "https://home.example"}, s, signer.verifier, health.New())
				if e != nil {
					t.Fatal(e)
				}
				b := browser.Start(func(req browser.Request) browser.Response {
					if !strings.HasPrefix(req.URL, testOrigin+"/") {
						return browser.Response{Status: 403}
					}
					r := httptest.NewRequest(req.Method, req.URL, strings.NewReader(req.PostData))
					for k, v := range req.Headers {
						r.Header.Set(k, v)
					}
					r.Header.Set("Accept-Language", lang)
					fresh := signer
					fresh.now = time.Now().UTC().Truncate(time.Second)
					fresh.sign(r, testOrigin, o)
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
				prefix := `const messages=` + web.SelectLanguage(lang).BrowserMessages() + `;const tr=s=>messages[s]||s;const clickT=async s=>click(tr(s));`
				run := func(js string) { b.Run(prefix + js) }
				for _, w := range []int{320, 390, 768, 1440} {
					b.Viewport(w, 1000)
					b.Navigate(testOrigin + "/collections")
					run(`await wait(()=>document.body.dataset.ready==='true');assert(el('#view-grid h3').textContent==='Order overview');assert(document.documentElement.scrollWidth<=innerWidth,'overview overflow');`)
					screenshot(t, b, fmt.Sprintf("overview-%s-%s-%d", lang, theme, w))
					run(`el('#view-grid a').click();await wait(()=>document.querySelector('.view-tools'));`)
					run(`await wait(()=>document.body.dataset.ready==='true');assert(document.querySelectorAll('tbody tr').length===2,'rows');assert(document.documentElement.scrollWidth<=innerWidth,'overflow');`)
					screenshot(t, b, fmt.Sprintf("view-%s-%s-%d", lang, theme, w))
					run(`el('tbody tr').click();assert(document.querySelectorAll('.record-details dd').length===2,'joined details');await clickT('Source records');assert(el('.source-record'),'source editor');`)
					b.Escape()
					run(`await wait(()=>!el('#editor').open);await clickT('Edit view');await wait(()=>document.querySelector('.view-join'));assert(document.querySelectorAll('.view-join').length===1);assert(document.documentElement.scrollWidth<=innerWidth,'editor overflow');`)
					screenshot(t, b, fmt.Sprintf("joins-%s-%s-%d", lang, theme, w))
					run(`await clickT('Columns');assert(document.querySelectorAll('.view-column').length===2);assert(document.documentElement.scrollWidth<=innerWidth,'columns overflow');`)
					screenshot(t, b, fmt.Sprintf("columns-%s-%s-%d", lang, theme, w))
					run(`await clickT('Joins');const control=el('.view-join select');control.value='inner';control.dispatchEvent(new Event('change'));await wait(()=>document.querySelectorAll('tbody tr').length===1);await clickT('Save view');await wait(()=>document.body.dataset.ready==='true'&&!document.querySelector('.view-join'));`)
					latest, err := s.RelationalView(t.Context(), o, v.ID)
					if err != nil {
						t.Fatal(err)
					}
					latest.Definition.Joins[0].Type = "left"
					v, e = s.WriteRelational(t.Context(), o, v.ID, store.ViewInput{Name: latest.Name, Revision: latest.Revision, Definition: latest.Definition, Schemas: latest.Schemas}, false)
					if e != nil {
						t.Fatal(e)
					}
				}
				run(`const nav=el('.view-mobile select');nav.value='/collections';nav.dispatchEvent(new Event('change'));await wait(()=>document.querySelector('#view-grid'));`)
				b.Navigate(testOrigin + "/collections/" + c.ID)
				run(`await wait(()=>document.body.dataset.ready==='true');await clickT('Collection settings');`)
				// Avoid the native confirmation while testing the dependency response itself.
				run(`window.confirm=()=>true;await clickT('Delete collection');await wait(()=>el('#editor-title').textContent===tr('Cannot delete collection'));assert(el('#editor .collection-card').textContent.includes('Order overview'));`)
				screenshot(t, b, fmt.Sprintf("blocked-%s-%s", lang, theme))
				b.Navigate(testOrigin + "/views/" + v.ID)
				run(`await wait(()=>document.body.dataset.ready==='true');const header=el('.topbar');window.headerFixture=header;await clickT('Filter');await clickT('Add filter');el('.filter-row input').value='Alice';await clickT('Apply filters');await wait(()=>document.querySelectorAll('tbody tr').length===1);await clickT('Sort');await clickT('Apply sort');await clickT('Edit view');await wait(()=>document.querySelector('.view-editor'));await clickT('Columns');const move=el('.view-column .view-moves button:nth-child(2)');move.click();await frame();assert(el('.view-column>span:nth-child(2)').textContent.includes('Customers'),'move');const alias=el('.view-column input');alias.value='Customer alias';alias.dispatchEvent(new Event('input',{bubbles:true}));await clickT('Preview');await wait(()=>el('thead th').textContent==='Customer alias');await clickT('Save view');await wait(()=>document.body.dataset.ready==='true'&&!document.querySelector('.view-editor'));assert(el('thead th').textContent==='Customer alias');assert(window.headerFixture===el('.topbar'),'stable header');`)
				b.Navigate(testOrigin + "/collections")
				run(`await clickT('Create view');await wait(()=>document.querySelector('.view-settings'));`)
				run(`await wait(()=>document.body.dataset.ready==='true');el('.view-settings input').value='New joined view';el('.view-settings input').dispatchEvent(new Event('input',{bubbles:true}));await clickT('Add join');await clickT('Add join');await wait(()=>!el('#editor').open&&document.querySelector('.view-join'));await clickT('Save view');await wait(()=>document.body.dataset.ready==='true'&&el('h1').textContent==='New joined view'&&!document.querySelector('.view-editor'));`)
				b.AssertNoErrors()
			})
		}
	}
}
