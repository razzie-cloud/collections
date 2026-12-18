(() => {
  'use strict';
  let collection, messages = {}, controller, query, selectedView = '', next = '', dirty = false, editorDirty = false;
  let initializedNode;
  let saveEditor, reloadEditor, activeRequest = false, currentURL=location.href, currentHistory=history.state;
  const rememberHistory=()=>{currentURL=location.href;currentHistory=history.state;};
  const $ = id => document.getElementById(id);
  const t = source => messages[source] || source;
  const types = () => ({text:t('Text'),number:t('Number'),boolean:t('Boolean'),date:t('Date'),enum:t('Enumeration'),url:t('URL'),json:t('JSON')});
  const emptyQuery = () => ({columns:[],search:'',filters:[],sort:{field:'',desc:true}});
  function el(tag, text, props = {}) { const n = document.createElement(tag); if (text !== null && text !== undefined) n.textContent = text; Object.assign(n, props); return n; }
  function button(text, fn, secondary = true) { const b=el('button',text,{type:'button',className:secondary?'secondary outline':''}); b.addEventListener('click',() => run(fn)); return b; }
  const paths = {
    upload:'M12 16V3m-5 5 5-5 5 5M4 15v5h16v-5',
    chevron:'m9 6 6 6-6 6',
    add:'M12 5v14M5 12h14',
    schema:'M4 5h16v14H4zM4 10h16M10 10v9M15 10v9',
    settings:'M3 7h3m4 0h11M3 17h11m4 0h3M6 4h4v6H6zM14 14h4v6h-4z',
    search:'M18 10a7.5 7.5 0 1 1-15 0 7.5 7.5 0 0 1 15 0Zm-2 5.5 5 5',
    filter:'M3 5h18l-7 8v5l-4 2v-7z',
    sort:'M7 4v16m-4-4 4 4 4-4M13 5h8m-8 5h6m-6 5h4',
    save:'M5 3h12l4 4v14H3V3zM8 3v6h8V3M8 21v-7h8v7',
    transfer:'M7 20V4m-4 4 4-4 4 4m6-4v16m-4-4 4 4 4-4',
    eye:'M2 12Q12 -3 22 12Q12 27 2 12ZM15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0',
    join:'M15 12a7 7 0 1 1-14 0 7 7 0 1 1 14 0M23 12a7 7 0 1 1-14 0 7 7 0 1 1 14 0',
    columns:'M3 4h18v16H3zM9 4v16M15 4v16',
    reset:'M4 4v6h6M4 10a8.5 8.5 0 1 1 1 7'
  };
  function iconElement(icon) {
    const svg=document.createElementNS('http://www.w3.org/2000/svg','svg');
    const path=document.createElementNS(svg.namespaceURI,'path');
    path.setAttribute('d',paths[icon]);
    svg.setAttribute('viewBox','0 0 24 24');
    svg.setAttribute('aria-hidden','true');
    svg.classList.add('icon');
    svg.append(path);
    return svg;
  }
  function action(icon, text, fn, primary=false) {
    const b=button(text,fn,!primary);
    const svg=iconElement(icon);
    b.title=text;
    b.dataset.action=icon;
    b.replaceChildren(svg,el('span',text));
    return b;
  }
  function label(text,control) {const l=el('label');if(control.type==='checkbox'){l.className='check-label';l.append(control,el('span',text));}else{l.append(document.createTextNode(text),control);}return l;}
  function input(value='',props={}) {return el('input',null,{type:'text',value,...props});}
  function option(value,text) {return el('option',text,{value});}
  function select(items,value) {const n=el('select');for(const [v,s] of items)n.append(option(v,s));n.value=value;return n;}
  function message(text,editor=false){const n=$(editor?'editor-feedback':'feedback');if(n)n.textContent=text;}
  function revisions(){return {revision:collection.revision,schema_revision:collection.schema_revision,data_revision:collection.data_revision};}
  class Raw { constructor(text){this.text=text;} }
  // Structured JSON stays raw through the browser, including numbers beyond JS precision.
  function encode(v){if(v instanceof Raw)return v.text;if(Array.isArray(v))return '['+v.map(encode).join(',')+']';if(v&&typeof v==='object')return '{'+Object.entries(v).map(([k,x])=>JSON.stringify(k)+':'+encode(x)).join(',')+'}';return JSON.stringify(v);}
  async function request(path,body,method='POST',download=false) {
    const response=await fetch(path,{method,signal:controller.signal,headers:body instanceof FormData?{}:{'Content-Type':'application/json','Accept':'application/json'},body:body===undefined?undefined:body instanceof FormData?body:encode(body),cache:'no-store'});
    if(!response.ok){let data;try{data=await response.json();}catch{data={error:t('Collections could not load or save this change. Try again.')};}
      if(data.dependencies){
        pristineClose();openEditor(t('Cannot delete collection'),root=>{
          root.append(el('p',t('Edit or delete these views before deleting the collection.')));
          for(const v of data.dependencies)root.append(viewLink(v));htmx.process(root);
        },async()=>pristineClose(),t('Close'));return Promise.reject(Object.assign(new Error(''),{name:'AbortError'}));
      }
      if(response.status===409){
        $('reload-editor').hidden=false;
        if(viewDraft&&!$('editor').open&&!$('view-reload')){
          const reload=button(t('Reload view sources'),async()=>{
            const latest=viewState.id?await request('/views/'+viewState.id,undefined,'GET'):null;
            viewSources=await Promise.all(JSON.parse($('collections-state').dataset.state).collections.map(c=>request('/collections/'+c.id,undefined,'GET')));
            if(latest)viewState=latest;
            // Keep the draft and let the user resolve removed field references.
            message(t('Saved revisions reloaded. Review your draft before saving.'));
            reload.remove();
          });reload.id='view-reload';$('heading-actions').append(reload);
        }
      }
      for(const [id,error] of Object.entries(data.fields||{})){const n=document.querySelector('[data-error="'+CSS.escape(id)+'"]');if(n)n.textContent=error;}
      const e=new Error(data.error);e.status=response.status;throw e;}
    return download?response.blob():response.json();
  }
  async function run(fn){try{await fn();}catch(e){if(e.name!=='AbortError')message(e instanceof TypeError?t('Collections could not load or save this change. Try again.'):e.message||t('Collections could not load or save this change. Try again.'),$('editor')?.open);}}
  function navigate(url){if(dirty&&!confirm(t('Discard unsaved changes?')))return;dirty=false;editorDirty=false;htmx.ajax('GET',url,{target:'#collections-app',swap:'outerHTML'});}
  function closeEditor(){if($('editor-fields').inert)return;if(editorDirty&&!confirm(t('Discard unsaved changes?')))return;editorDirty=false;dirty=!!viewDraft;$('editor').close();}
  function openEditor(title,render,save,saveText=t('Save changes')) {
    $('editor-title').textContent=title;$('editor-fields').replaceChildren();$('editor-feedback').textContent='';$('reload-editor').hidden=true;$('editor-actions').replaceChildren(button(t('Cancel'),closeEditor));
    const submit=el('button',saveText,{type:'submit'});$('editor-actions').append(submit);saveEditor=save;reloadEditor=null;render($('editor-fields'));
    editorDirty=false;dirty=!!viewDraft;$('editor').showModal();$('editor-form').scrollTop=0;
  }
  function validateForm(){if(!$('editor-form').checkValidity()){message(t('Check the fields and submitted values.'),true);return false;}return true;}
  function pristineClose(){activeRequest=false;dirty=false;editorDirty=false;$('editor').close();}
  async function refreshCollection(){collection=await request('/collections/'+collection.id,undefined,'GET');$('record-count').textContent=collection.row_count;document.querySelector('h1').textContent=collection.name;document.title=collection.name+' · '+t('Collections')+' · Razzie Cloud';
    for(const a of document.querySelectorAll('.sidebar a')){if(a.getAttribute('href')==='/collections/'+collection.id)a.querySelector('span').textContent=collection.name;}}
  function fieldControl(f,value,jsonText){
    let n;if(f.type==='boolean'){n=select([['true',t('True')],['false',t('False')]],String(value??true));}
    else if(f.type==='enum'){n=select(f.choices.map(c=>[c.id,c.label]),value??f.choices[0]?.id);}
    else if(f.type==='json'){n=el('textarea',null,{value:jsonText??(value==null?'{}':JSON.stringify(value)),rows:4});}
    else{n=input(value??'',{type:f.type==='url'?'url':'text'});if(f.type==='number')n.inputMode='decimal';if(f.type==='date'){n.placeholder=t('YYYY-MM-DD');n.pattern='[0-9]{4}-[0-9]{2}-[0-9]{2}';}}
    n.dataset.value=f.id;return n;
  }
  function valueOf(f,n){if(f.type==='boolean')return n.value==='true';if(f.type==='json'){let value;try{value=JSON.parse(n.value);}catch{throw new Error(t('JSON fields need an object or array.'));}if(!value||typeof value!=='object')throw new Error(t('JSON fields need an object or array.'));return new Raw(n.value);}return n.value;}
  function recordEditor(record=null){
    let recordID=record?.id,revision=record?.revision||0,requestID=crypto.randomUUID(),lastPayload='';let controls=new Map();
    const render=(root,draft=null)=>{
      controls=new Map();for(const f of collection.fields){const value=draft?.[f.id]??record?.values[f.id],box=el('section');
        const set=input('',{type:'checkbox',checked:f.required||(draft?Object.hasOwn(draft,f.id):record?Object.hasOwn(record.values,f.id):false)});
        const n=fieldControl(f,value,record?.json_text?.[f.id]);if(value instanceof Raw)n.value=value.text;
        n.required=f.required;n.id='record-'+f.id;box.className='record-field';box.append(el('label',f.label+(f.required?' *':''),{htmlFor:n.id}));
        const nullValue=input('',{type:'checkbox',checked:!f.required&&value===null});
        if(!f.required){const states=el('div',null,{className:'value-state'});states.append(label(t('Set value'),set),label(t('Null value'),nullValue));box.append(states);const update=()=>{n.disabled=!set.checked||nullValue.checked;nullValue.disabled=!set.checked;};set.addEventListener('change',update);nullValue.addEventListener('change',update);update();}
        const error=el('small','',{className:'field-error',id:'error-'+f.id});error.dataset.error=f.id;n.setAttribute('aria-describedby',error.id);box.append(n,error);root.append(box);controls.set(f.id,{f,n,set,nullValue});
      }
    };
    const values=()=>{const v={};for(const [id,{f,n,set,nullValue}] of controls){if(set.checked)v[id]=nullValue.checked?null:valueOf(f,n);}return v;};
    openEditor(record?t('Edit record'):t('Add record'),render,async()=>{
      if(!validateForm())return;const payload={schema_revision:collection.schema_revision,revision,values:values()};const encoded=encode(payload);if(encoded!==lastPayload){requestID=crypto.randomUUID();lastPayload=encoded;}payload.request_id=requestID;
      await request('/collections/'+collection.id+'/records'+(recordID?'/'+recordID:''),payload,recordID?'PATCH':'POST');pristineClose();await refreshCollection();await loadTable();
    });
    reloadEditor=async()=>{
      const draft=values(),oldFields=collection.fields;await refreshCollection();if(recordID){const current=await request('/collections/'+collection.id+'/records/'+recordID,undefined,'GET');revision=current.revision;}
      $('editor-fields').replaceChildren();render($('editor-fields'),draft);const removed=oldFields.filter(f=>!collection.fields.some(n=>n.id===f.id));if(removed.length){$('editor-fields').append(el('p',t('Removed fields remain here for copying.')),el('pre',encode(Object.fromEntries(removed.map(f=>[f.label,draft[f.id]??null])))));}
      message(t('Saved revisions reloaded. Review your draft before saving.'),true);$('reload-editor').hidden=true;
    };
    if(recordID)$('editor-actions').prepend(button(t('Delete record'),async()=>{if(!confirm(t('Permanently delete this record?')))return;await request('/collections/'+collection.id+'/records/'+recordID,{schema_revision:collection.schema_revision,revision},'DELETE');pristineClose();await refreshCollection();await loadTable();}));
  }
  function schemaBuilder(root,initial,editingExisting=false){
    const list=el('div');root.append(list);let fields=structuredClone(initial);
    const add=(f)=>{
      const box=el('section',null,{className:'schema-field'});box.dataset.id=f.id;const grid=el('div',null,{className:'field-grid'});
      const name=input(f.label,{required:true,maxLength:100});const kind=select(Object.entries(types()),f.type);kind.disabled=editingExisting&&initial.some(x=>x.id===f.id);grid.append(label(t('Field name'),name),label(t('Field type'),kind));box.append(grid);
      const required=input('',{type:'checkbox',checked:f.required});box.append(label(t('Required'),required));const choices=el('div');box.append(choices);let syncBackfill=()=>{};
      const addChoice=c=>{const row=el('div',null,{className:'choice-row'});row.dataset.id=c.id;row.append(label(t('Choice label'),input(c.label,{required:true,maxLength:100})),button(t('Remove'),()=>{row.remove();syncBackfill();invalidate();}));choices.append(row);syncBackfill();};
      for(const c of f.choices||[])addChoice(c);const choiceAdd=button(t('Add choice'),()=>{addChoice({id:crypto.randomUUID(),label:''});invalidate();});box.append(choiceAdd);
      const updateType=()=>{choices.hidden=choiceAdd.hidden=kind.value!=='enum';for(const n of choices.querySelectorAll('input'))n.disabled=kind.value!=='enum';if(kind.value==='enum'&&!choices.children.length)addChoice({id:crypto.randomUUID(),label:''});};kind.addEventListener('change',updateType);updateType();
      let backfill=null,backfillSet=null;
      if(editingExisting){backfillSet=input('',{type:'checkbox'});const container=el('div',null,{className:'backfill'});container.append(label(t('Backfill missing values'),backfillSet));backfill=fieldControl(f,null);backfill.disabled=true;container.append(label(t('Backfill value'),backfill));backfillSet.addEventListener('change',()=>{backfill.disabled=!backfillSet.checked;});box.append(container);syncBackfill=()=>{const next=fieldControl({...f,type:kind.value,choices:[...choices.children].map(c=>({id:c.dataset.id,label:c.querySelector('input').value}))},null);next.disabled=!backfillSet.checked;backfill.replaceWith(next);backfill=next;};kind.addEventListener('change',syncBackfill);choices.addEventListener('input',syncBackfill);}
      const toolbar=el('div',null,{className:'toolbar'});toolbar.append(button(t('Move up'),()=>{if(box.previousElementSibling)list.insertBefore(box,box.previousElementSibling);invalidate();}),button(t('Move down'),()=>{if(box.nextElementSibling)list.insertBefore(box.nextElementSibling,box);invalidate();}),button(t('Remove field'),()=>{box.remove();invalidate();}));box.append(toolbar);list.append(box);
      box.read=()=>({id:f.id,label:name.value.trim(),type:kind.value,required:required.checked,...(kind.value==='enum'?{choices:[...choices.children].map(c=>({id:c.dataset.id,label:c.querySelector('input').value.trim()}))}:{})});
      box.backfill=()=>backfillSet?.checked?valueOf(box.read(),backfill):undefined;
    };
    let onChange=()=>{};function invalidate(){dirty=true;editorDirty=true;onChange();}
    list.addEventListener('input',invalidate);list.addEventListener('change',invalidate);for(const f of fields)add(f);
    root.append(button(t('Add field'),()=>{add({id:crypto.randomUUID(),label:'',type:'text',required:false});invalidate();}));
    return {read:()=>[...list.children].map(b=>b.read()),backfill:()=>Object.fromEntries([...list.children].filter(b=>b.backfill()!==undefined).map(b=>[b.dataset.id,b.backfill()])),onChange:fn=>{onChange=fn;}};
  }
  function newCollection(){let name,builder,requestID=crypto.randomUUID(),previous='';openEditor(t('Create collection'),root=>{name=input('',{required:true,maxLength:100});root.append(label(t('Collection name'),name));builder=schemaBuilder(root,[{id:crypto.randomUUID(),label:'',type:'text',required:true}]);},async()=>{if(!validateForm())return;const payload={name:name.value.trim(),fields:builder.read()};const encoded=encode(payload);if(encoded!==previous){requestID=crypto.randomUUID();previous=encoded;}const c=await request('/collections',{...payload,request_id:requestID});pristineClose();navigate('/collections/'+c.id);},t('Create collection'));}
  function editSchema(){let builder,preview,proposal,summary,apply;
    const invalidate=()=>{preview=null;apply.disabled=true;summary.replaceChildren();};
    openEditor(t('Edit schema'),root=>{
      root.append(el('p',t('Field IDs stay stable when labels or order change. Type conversions are not available.')));builder=schemaBuilder(root,collection.fields,true);builder.onChange(invalidate);summary=el('div');root.append(button(t('Preview changes'),async()=>{
        proposal={...revisions(),fields:builder.read(),backfill:builder.backfill()};preview=await request('/collections/'+collection.id+'/schema/preview',proposal);summary.replaceChildren(el('p',t('Affected records:')+' '+preview.affected_rows),el('p',t('Removed values:')+' '+preview.removed_values),el('p',t('Backfilled values:')+' '+preview.backfilled_values));
        const table=el('table');const head=el('tr');head.append(el('th',t('Before')),el('th',t('After')));table.append(head);
        const describe=f=>f?f.label+' · '+types()[f.type]+' · '+(f.required?t('Required'):t('Optional'))+(f.choices?' · '+f.choices.map(c=>c.label).join(', '):''):t('Removed');
        for(let i=0;i<Math.max(preview.before.length,preview.after.length);i++){const tr=el('tr');tr.append(el('td',preview.before[i]?describe(preview.before[i]):t('New field')),el('td',describe(preview.after[i])));table.append(tr);}
        const wrap=el('div',null,{className:'preview-table'});wrap.append(table);summary.append(wrap);
        if(preview.broken_views.length)summary.append(el('p',t('Update or remove saved views that reference these fields.')+' '+preview.broken_views.map(id=>JSON.parse($('collections-state').dataset.state).views.find(v=>v.id===id)?.name||id).join(', ')));
        if(preview.affected_sources?.length)summary.append(el('p',t('These connections will need mapping review:')+' '+preview.affected_sources.map(g=>g.source.name).join(', ')));
        apply.disabled=preview.broken_views.length>0;
      }),summary);
    },async()=>{
      if(!preview)return;if(preview.removed_values&&!confirm(t('Permanently remove the reviewed values?')+' '+preview.removed_values))return;
      await request('/collections/'+collection.id+'/schema/apply',{...proposal,confirm:preview.removed_values>0,preview_digest:preview.digest,affected_count:preview.affected_rows});pristineClose();await refreshCollection();query=emptyQuery();selectedView='';await renderCollection();
    },t('Apply reviewed changes'));apply=$('editor-actions').querySelector('[type=submit]');apply.disabled=true;
    reloadEditor=async()=>{await refreshCollection();invalidate();message(t('Saved revisions reloaded. Request a new preview.'),true);};
  }
  function collectionSettings(){let name;openEditor(t('Collection settings'),root=>{name=input(collection.name,{required:true,maxLength:100});root.append(label(t('Collection name'),name));},async()=>{await request('/collections/'+collection.id,{...revisions(),name:name.value.trim()},'PATCH');pristineClose();await refreshCollection();});
    $('editor-actions').prepend(button(t('Delete collection'),async()=>{if(!confirm(t('Permanently delete this collection and all its records?')+' '+collection.row_count))return;await request('/collections/'+collection.id,{...revisions(),confirm:true},'DELETE');pristineClose();navigate('/collections');}));reloadEditor=async()=>{await refreshCollection();message(t('Saved revisions reloaded. Review your draft before saving.'),true);};}
  function display(f,value,record){if(value===null)return t('Null');if(value===undefined)return t('Unset');if(f.type==='boolean')return value?t('True'):t('False');if(f.type==='enum')return f.choices.find(c=>c.id===value)?.label||value;if(f.type==='json')return record?.json_text?.[f.id]||JSON.stringify(value);return String(value);}
  function jsonBranch(key,value,depth=0){
    const name=el('span',key,{className:'json-key'});
    if(value===null||typeof value!=='object'||value instanceof Raw){
      const line=el('div');
      line.append(name,' ',el('span',value instanceof Raw?value.text:JSON.stringify(value),
        {className:typeof value==='string'?'json-string':'json-literal'}));
      return line;
    }
    const array=Array.isArray(value),keys=Object.keys(value);
    if(!keys.length){
      const line=el('div');line.append(name,array?' []':' {}');return line;
    }
    const group=el('details'),summary=el('summary');
    summary.append(name,' ',array?'['+keys.length+']':'{'+keys.length+'}');
    group.append(summary);
    function expand(){
      const children=el('div');
      for(const k of keys)children.append(jsonBranch(array?'['+k+']':JSON.stringify(k)+':',value[k],depth+1));
      group.append(children);
    }
    if(depth<2){expand();group.open=true;}
    else group.addEventListener('toggle',expand,{once:true});
    return group;
  }
  function inspectJSON(label,text){
    const dialog=el('dialog',null,{className:'json-viewer'}),article=el('article');
    dialog.setAttribute('aria-label',label);
    const heading=el('div',null,{className:'dialog-heading'});
    heading.append(el('h2',label),button(t('Close'),()=>dialog.close()));
    const tree=el('div',null,{className:'json-tree',tabIndex:0});
    // Older engines lack reviver source text. Never show a rounded number.
    let exact=true;
    const value=JSON.parse(text,(_,v,context)=>{
      if(typeof v!=='number')return v;
      if(!context?.source)exact=false;
      return new Raw(context?.source);
    });
    tree.append(exact?jsonBranch('',value):text);
    article.append(heading,tree);dialog.append(article);document.body.append(dialog);
    dialog.addEventListener('close',()=>dialog.remove(),{once:true});
    dialog.showModal();
  }
  function resultCell(f,record,missing,tag='td'){
    const td=el(tag),value=record.values[f.id],text=display(f,value,record);
    td.dataset.type=value==null?'missing':f.type;
    if(f.type==='url'&&typeof value==='string'){
      td.append(el('a',value,{href:value,target:'_blank',rel:'noopener noreferrer',title:value}));
    }else if(f.type==='json'&&value!=null){
      const preview=button(text.length>64?text.slice(0,63)+'…':text,()=>inspectJSON(f.label,text),false);
      preview.className='json-preview';
      preview.title=t('View JSON');
      preview.setAttribute('aria-label',preview.title+' · '+f.label);
      preview.setAttribute('aria-haspopup','dialog');
      td.append(preview);
    }else{
      td.textContent=value==null?(missing??text):text;
      td.title=td.textContent;
    }
    return td;
  }
  function inspectRecord(fields,record,sources){
    openEditor(t('Record details'),root=>{
      const list=el('dl',null,{className:'record-details'});
      for(const field of fields){
        list.append(el('dt',field.label),resultCell(field,record,sources?'—':undefined,'dd'));
      }
      root.append(list);
    },()=>{
      pristineClose();
      if(sources)return viewRecords(record,sources);
      recordEditor(record);
    },sources?t('Source records'):t('Edit record'));
  }
  async function loadTable(cursor=''){
    const p=await request('/collections/'+collection.id+'/query',{schema_revision:collection.schema_revision,query,cursor});next=p.next;
    const container=$('table-container');if(!container)return;
    document.querySelector('[data-action="filter"]').classList.toggle('active',!!(query.filters?.length||query.columns?.length));
    document.querySelector('[data-action="sort"]').classList.toggle('active',!!query.sort.field||!query.sort.desc);
    container.replaceChildren();const table=el('table'),thead=el('thead'),header=el('tr');
    const fields=p.columns.map(id=>collection.fields.find(f=>f.id===id));for(const f of fields){
      const th=el('th',f.label,{scope:'col',title:f.label});
      th.dataset.type=f.type;
      header.append(th);
    }
    thead.append(header);table.append(thead);const tbody=el('tbody');
    for(const r of p.records){const tr=el('tr',null,{tabIndex:0});tr.dataset.record=r.id;tr.setAttribute('aria-label',t('Open record')+' '+r.id);const open=async()=>{const record=await request('/collections/'+collection.id+'/records/'+r.id,undefined,'GET');inspectRecord(collection.fields,record);};tr.addEventListener('click',e=>{if(!e.target.closest('a,button'))run(open);});tr.addEventListener('keydown',e=>{if(e.target===tr&&(e.key==='Enter'||e.key===' ')){e.preventDefault();run(open);}});
      for(const f of fields)tr.append(resultCell(f,r));
      tbody.append(tr);
    }table.append(tbody);container.append(table);$('empty-result').hidden=p.records.length>0;$('empty-result').textContent=collection.row_count===0?t('This collection is empty. Add or import a record.'):t('No records match this query.');$('next-page').hidden=!next;dirty=false;
  }
  function filterEditor(context=collection,q=query,onApply=null){let rows,columns;openEditor(t('Filter and columns'),root=>{
    rows=el('div');root.append(rows);const add=(filter={field:context.fields[0].id,op:'eq',value:''})=>{
      const row=el('div',null,{className:'filter-row'});const field=select(context.fields.map(f=>[f.id,f.label]),filter.field);const op=select([['eq',t('Equals')],['missing',t('Is missing')],['contains',t('Contains text')],['lt',t('Less than')],['lte',t('At most')],['gt',t('Greater than')],['gte',t('At least')]],filter.op);
      const updateOps=()=>{const f=context.fields.find(f=>f.id===field.value);for(const n of op.options)n.disabled=!(n.value==='missing'||(f.type!=='json'&&n.value==='eq')||(f.type==='text'&&n.value==='contains')||(['number','date'].includes(f.type)&&['lt','lte','gt','gte'].includes(n.value)));if(op.selectedOptions[0].disabled)op.value=f.type==='json'?'missing':'eq';};updateOps();let control=fieldControl(context.fields.find(f=>f.id===field.value),filter.value);const valueLabel=label(t('Value'),control);row.append(label(t('Field'),field),label(t('Operator'),op),valueLabel,button(t('Remove'),()=>row.remove()));rows.append(row);
      const update=()=>{const f=context.fields.find(f=>f.id===field.value),next=fieldControl(f,null);control.replaceWith(next);control=next;control.disabled=op.value==='missing';};field.addEventListener('change',()=>{updateOps();update();});op.addEventListener('change',()=>{control.disabled=op.value==='missing';});control.disabled=op.value==='missing';
      row.read=()=>{const f=context.fields.find(f=>f.id===field.value);return {field:f.id,op:op.value,...(op.value==='missing'?{}:{value:valueOf(f,control)})};};
    };for(const f of q.filters||[])add(f);root.append(button(t('Add filter'),()=>add()),...(onApply?[]:[el('h3',t('Visible columns'))]));columns=el('div',null,{className:'column-options'});for(const f of context.fields){const c=input('',{type:'checkbox',checked:!q.columns.length||q.columns.includes(f.id)});c.dataset.column=f.id;columns.append(label(f.label,c));}if(!onApply)root.append(columns);
    },async()=>{q.filters=[...rows.children].map(r=>r.read());if(!onApply)q.columns=[...columns.querySelectorAll('input:checked')].map(n=>n.dataset.column);if(!onApply&&!q.columns.length)throw new Error(t('Choose at least one column.'));pristineClose();if(onApply)await onApply(q);else await loadTable();},t('Apply filters'));}
  function sortEditor(context=collection,q=query,onApply=null){let field,direction;openEditor(t('Sort'),root=>{field=select([['',t('Last updated')],...context.fields.filter(f=>f.type!=='json').map(f=>[f.id,f.label])],q.sort.field);direction=select([['desc',t('Descending')],['asc',t('Ascending')]],q.sort.desc?'desc':'asc');root.append(label(t('Sort field'),field),label(t('Direction'),direction));},async()=>{q.sort={field:field.value,desc:direction.value==='desc'};pristineClose();if(onApply)await onApply(q);else await loadTable();},t('Apply sort'));}
  function viewEditor(){let name;const selected=$('saved-view').value;let old=collection.views.find(v=>v.id===selected);openEditor(t('Save view'),root=>{name=input(old?.name||'',{required:true,maxLength:100});root.append(label(t('View name'),name));},async()=>{if(!validateForm())return;const saved=await request('/collections/'+collection.id+'/views'+(old?'/'+old.id:''),{name:name.value.trim(),revision:old?.revision||0,schema_revision:collection.schema_revision,query},old?'PATCH':'POST');selectedView=saved.id;pristineClose();await refreshCollection();await renderCollection();});
    if(old)$('editor-actions').prepend(button(t('Delete view'),async()=>{if(!confirm(t('Delete this saved view?')))return;await request('/collections/'+collection.id+'/views/'+old.id,{revision:old.revision,schema_revision:collection.schema_revision},'DELETE');pristineClose();await refreshCollection();query=emptyQuery();selectedView='';await renderCollection();}));reloadEditor=async()=>{await refreshCollection();old=collection.views.find(v=>v.id===selected);if(selected&&!old)throw new Error(t('This collection, record or view is unavailable.'));message(t('Saved revisions reloaded. Review your draft before saving.'),true);};}
  function filePicker(root){
    const file=input('',{type:'file',accept:'.csv,.json,text/csv,application/json',hidden:true});
    const fileName=el('span',t('No file selected'));
    file.addEventListener('change',()=>{fileName.textContent=file.files[0]?.name||t('No file selected');});
    const picker=el('div',null,{className:'toolbar'});
    picker.append(el('span',t('File')),button(t('Choose file'),()=>file.click()),fileName);
    root.append(picker,file);
    return file;
  }
  // Locate the byte boundary only. The server decodes the original bytes,
  // including quoted CSV newlines and JSON numbers beyond JS precision.
  async function sampleFile(file,format){
    let quoted=false,escaped=false,depth=0,rows=0,arrayDepth=0,token='',key='',nonempty=false;
    const limit=file.size;
    for(let offset=0;offset<limit;offset+=65536){
      const bytes=new Uint8Array(await file.slice(offset,Math.min(limit,offset+65536)).arrayBuffer());
      for(let i=0;i<bytes.length;i++){
        const c=String.fromCharCode(bytes[i]);
        if(format==='csv'){
          if(c==='"')quoted=!quoted;
          if(c==='\n'&&!quoted){
            if(nonempty&&++rows===11)return file.slice(0,offset+i+1);
            nonempty=false;
          }else if(c!=='\r')nonempty=true;
          continue;
        }
        if(quoted){
          if(escaped)escaped=false;
          else if(c==='\\')escaped=true;
          else if(c==='"'){quoted=false;if(depth===1)key=token;}
          else if(depth===1&&token.length<8)token+=c;
        }else if(c==='"'){quoted=true;token='';}
        else if(c==='['||c==='{'){
          if(c==='['&&(depth===0||depth===1&&key==='records'))arrayDepth=depth+1;
          depth++;
        }else if(c===']'||c==='}'){
          depth--;
          if(arrayDepth&&depth===arrayDepth&&c==='}'&&++rows===10)return file.slice(0,offset+i+1);
        }
      }
    }
    return file;
  }
  async function uploadFile(path,file,metadata){
    if(!file)throw new Error(t('Choose a CSV or JSON file.'));
    if(file.size>Number($('collections-state').dataset.maxOwnerBytes))throw new Error(t('The request is too large.'));
    const preview=path.endsWith('/preview');
    const part=preview?await sampleFile(file,metadata.format):file;
    const form=new FormData();
    form.append('file',part,file.name);
    form.append('metadata',JSON.stringify(metadata));
    if(preview){
      const result=await request(path,form);
      result.preview_bytes=part.size;
      return result;
    }
    const bar=el('progress',null,{max:100,value:0}),status=el('span',t('Uploading…'));
    const progress=el('label');
    progress.append(status,bar);
    $('editor-feedback').replaceChildren(progress);
    const fields=$('editor-fields'),cancel=$('editor-actions').querySelector('[type=button]'),close=$('close-editor');
    fields.inert=cancel.disabled=close.disabled=true;
    progress.scrollIntoView({block:'nearest'});
    const xhr=new XMLHttpRequest(),signal=controller.signal,abort=()=>xhr.abort();
    try{
      return await new Promise((resolve,reject)=>{
        xhr.open('POST',path);
        xhr.responseType='json';
        signal.addEventListener('abort',abort,{once:true});
        xhr.upload.onprogress=e=>{
          if(e.lengthComputable){
            bar.value=Math.floor(100*e.loaded/e.total);
            status.textContent=t('Uploading…')+' '+bar.value+'%';
          }
        };
        xhr.upload.onload=()=>{status.textContent=t('Importing records…');bar.removeAttribute('value');};
        xhr.onerror=()=>reject(new TypeError());
        xhr.onabort=()=>reject(new DOMException('','AbortError'));
        xhr.onload=()=>{
          const data=xhr.response;
          if(xhr.status===201&&data)return resolve(data);
          if(xhr.status===409)$('reload-editor').hidden=false;
          const row=data?.preview?.errors?.[0];
          reject(new Error(row?t('Row')+' '+row.row+' · '+Object.values(row.fields).join(' '):data?.error||t('Collections could not load or save this change. Try again.')));
        };
        xhr.send(form);
      });
    }finally{
      signal.removeEventListener('abort',abort);
      progress.remove();
      fields.inert=cancel.disabled=close.disabled=false;
    }
  }
  function importReview(review,preview,fields){
    review.replaceChildren(el('p',t('Previewed records')+' · '+preview.rows));
    for(const error of preview.errors){
      const labels=Object.entries(error.fields).map(([id,e])=>(fields.find(f=>f.id===id)?.label||id)+': '+e).join('; ');
      review.append(el('p',t('Row')+' '+error.row+' · '+labels));
    }
    if(!preview.sample.length)return;
    const table=el('table'),head=table.createTHead().insertRow(),body=table.createTBody();
    for(const f of fields)head.append(el('th',f.label+' · '+types()[f.type],{scope:'col'}));
    for(const row of preview.sample){
      const tr=body.insertRow();
      for(const f of fields){
        const value=row[f.id];
        tr.append(el('td',f.type==='json'&&typeof value==='string'?value:display(f,value)));
      }
    }
    const wrap=el('div',null,{className:'preview-table'});
    wrap.append(table);review.append(wrap);
  }
  function collectionFromFile(){
    const name=input('',{required:true,maxLength:100}),review=el('div');
    let file,preview,format,requestID,suggested='';
    const previewFile=async()=>{
      preview=null;review.replaceChildren();message('',true);
      $('reload-editor').hidden=true;
      $('editor-actions').querySelector('[type=submit]').disabled=true;
      const selected=file.files[0];
      if(!selected)return;
      if(!/\.(csv|json)$/i.test(selected.name)&&!['application/json','text/csv'].includes(selected.type))throw new Error(t('Choose a CSV or JSON file.'));
      format=selected.name.toLowerCase().endsWith('.json')||selected.type==='application/json'?'json':'csv';
      if(!name.value||name.value===suggested){
        suggested=selected.name.replace(/\.(csv|json)$/i,'').trim().slice(0,100);
        name.value=suggested;
      }
      requestID=crypto.randomUUID();
      const current=()=>file.isConnected&&file.files[0]===selected&&$('editor').open;
      try{
        const result=await uploadFile('/collections/new/import/preview',selected,{format});
        if(!current())return;
        preview=result;
      }catch(error){
        if(current())throw error;
        return;
      }
      importReview(review,preview,preview.fields||[]);
      $('editor-actions').querySelector('[type=submit]').disabled=!preview.valid;
    };
    openEditor(t('Create from file'),root=>{
      root.append(el('p',t('Choose a CSV with headers or a JSON array of objects. Review the detected fields before creating the collection.')),
        el('p',t('Preview the first 10 records. The full UTF-8 file uploads when you confirm. CSV uses \\N for unset, \\0 for null and doubles a leading backslash.')));
      file=filePicker(root);
      root.append(label(t('Collection name'),name),review);
      $('editor-actions').querySelector('[type=submit]').disabled=true;
      name.addEventListener('input',()=>{requestID=crypto.randomUUID();});
      file.addEventListener('change',()=>run(previewFile));
    },async()=>{
      if(!preview?.valid||!validateForm())return;
      const c=await uploadFile('/collections/new/import/apply',file.files[0],{
        name:name.value.trim(),format,request_id:requestID,preview_bytes:preview.preview_bytes,file_digest:preview.file_digest
      });
      pristineClose();navigate('/collections/'+c.id);
    },t('Create collection'));
    reloadEditor=previewFile;
  }
  function transferEditor(){let file,format,mappings,preview,review,requestID=crypto.randomUUID(),apply,scope;const chosen=new Map();
    const invalidate=()=>{preview=null;review.replaceChildren();apply.disabled=true;requestID=crypto.randomUUID();};
    const metadata=()=>({request_id:requestID,schema_revision:collection.schema_revision,format:format.value,mapping:Object.fromEntries(chosen),preview_bytes:preview?.preview_bytes,file_digest:preview?.file_digest||''});
    const upload=action=>uploadFile('/collections/'+collection.id+'/import/'+action,file.files[0],metadata());
    openEditor(t('Import / Export'),root=>{
      root.append(el('h3',t('Append records')),el('p',t('Preview the first 10 records. The full UTF-8 file uploads when you confirm. CSV uses \\N for unset, \\0 for null and doubles a leading backslash.')));
      file=filePicker(root);format=select([['csv',t('CSV')],['json',t('JSON')]],'csv');file.addEventListener('change',()=>{chosen.clear();mappings.replaceChildren();invalidate();});format.addEventListener('change',invalidate);
      mappings=el('div');review=el('div');root.append(file,label(t('Format'),format),mappings,button(t('Preview import'),async()=>{
        const id=requestID,result=await upload('preview');
        if(!file.isConnected||requestID!==id)return;
        preview=result;mappings.replaceChildren();for(const key of preview.keys||[]){const guess=collection.fields.find(f=>f.id===key||f.label===key);const mapping=select([['',t('Ignore column')],...collection.fields.map(f=>[f.id,f.label])],chosen.get(key)??guess?.id??'');if(guess&&!chosen.has(key))chosen.set(key,guess.id);mapping.addEventListener('change',()=>{chosen.set(key,mapping.value);invalidate();});mappings.append(label(key,mapping));}
        importReview(review,preview,collection.fields);apply.disabled=!preview.valid;
      }),review,el('hr'),el('h3',t('Export records')),el('p',t('CSV neutralizes formula-like text with an apostrophe. Use JSON for exact transfer.')));
      scope=select([['filtered',t('Current filtered set')],['whole',t('Whole collection')]],'filtered');root.append(label(t('Export scope'),scope));const tools=el('div',null,{className:'toolbar'});
      for(const format of ['json','csv'])tools.append(button(format==='json'?t('Download JSON'):t('Download CSV'),async()=>{
        const blob=await request('/collections/'+collection.id+'/export',{schema_revision:collection.schema_revision,query:scope.value==='whole'?emptyQuery():query,cursor:'',format},'POST',true);const url=URL.createObjectURL(blob),a=el('a',null,{href:url,download:'collections.'+format});document.body.append(a);a.click();a.remove();setTimeout(()=>URL.revokeObjectURL(url),1000);
      }));root.append(tools);
    },async()=>{if(!preview?.valid)return;await upload('apply');pristineClose();await refreshCollection();await loadTable();},t('Append all records'));apply=$('editor-actions').querySelector('[type=submit]');apply.disabled=true;reloadEditor=async()=>{await refreshCollection();invalidate();message(t('Saved revisions reloaded. Request a new preview.'),true);};
  }
  async function renderCollection(){
    const content=$('collections-content');
    content.replaceChildren();
    $('record-count').textContent=collection.row_count;
    $('heading-actions').replaceChildren(
      action('schema',t('Edit schema'),editSchema),
      action('settings',t('Collection settings'),collectionSettings),
      action('add',t('Add record'),()=>recordEditor(),true)
    );
    const bar=el('div',null,{className:'querybar'}),saved=select([['',t('All records')],...collection.views.map(v=>[v.id,v.name])],selectedView);saved.id='saved-view';saved.addEventListener('change',()=>run(async()=>{selectedView=saved.value;query=structuredClone(collection.views.find(v=>v.id===saved.value)?.query||emptyQuery());search.value=query.search;await loadTable();}));
    const search=input(query.search,{type:'text',maxLength:512});
    const submitSearch=async()=>{query.search=search.value;await loadTable();};
    search.addEventListener('keydown',e=>{if(e.key==='Enter'){e.preventDefault();run(submitSearch);}});
    bar.append(label(t('Saved view'),saved),label(t('Search text fields'),search),action('search',t('Search'),submitSearch,true));
    const toolbar=el('div',null,{className:'toolbar query-actions'});
    toolbar.append(
      action('filter',t('Filter'),filterEditor),
      action('sort',t('Sort'),sortEditor),
      action('save',t('Save view'),viewEditor),
      action('reset',t('Reset query'),async()=>{query=emptyQuery();selectedView='';await renderCollection();}),
      action('transfer',t('Import / Export'),transferEditor)
    );
    const controls=el('div',null,{className:'query-panel'});
    controls.append(bar,toolbar);
    content.append(controls);
    content.append(el('div',null,{id:'table-container',className:'table-scroll'}),el('p','',{id:'empty-result',className:'empty'}),button(t('Next 50 records'),async()=>{await loadTable(next);}));content.lastElementChild.id='next-page';await loadTable();
  }
  let viewState, viewDraft, viewSources=[], viewTab='joins', viewPage, viewSearch='', viewQuery;
  const sourceKeys=d=>[d.primary,...d.joins.map(j=>j.collection)];
  function allViewFields(d){
    return sourceKeys(d).flatMap(id=>{const c=viewSources.find(c=>c.id===id);return (c?.fields||[]).map(f=>({...f,id:c.id+'.'+f.id,label:c.name+' · '+f.label}));});
  }
  function viewPayload(d){return {view_id:viewState?.id||"",name:viewDraft?.name||viewState.name,revision:viewState?.revision||0,definition:d,schemas:Object.fromEntries(viewSources.map(c=>[c.id,c.schema_revision]))};}
  function viewLink(v){
    const a=el('a',null,{href:'/views/'+v.id,className:'collection-card'});
    a.append(iconElement('eye'),el('div'),iconElement('chevron'));
    a.children[1].append(el('h3',v.name),el('p',v.sources.map(c=>c.name).join(' · ')));
    a.setAttribute('hx-get',a.href);a.setAttribute('hx-target','#collections-app');a.setAttribute('hx-swap','outerHTML');return a;
  }
  async function renderView(state){
    $('main').classList.add('relational');
    for(const a of document.querySelectorAll('.sidebar [aria-current]'))a.removeAttribute('aria-current');
    const active=document.querySelector('.sidebar a[href="'+location.pathname+'"]');active?.setAttribute('aria-current','page');
    const nav=el('div',null,{className:'view-mobile'});
    for(const [text,items,current] of [
      [t('Collections'),[['/collections',t('Overview')],...state.collections.map(c=>['/collections/'+c.id,c.name])],''],
      [t('Views'),state.views.map(v=>['/views/'+v.id,v.name]),state.view?'/views/'+state.view.id:'']
    ]){
      if(!items.length)continue;
      const choice=select([['',text],...items],current);
      choice.setAttribute('aria-label',text);
      choice.addEventListener('change',()=>{
        const url=choice.value;
        choice.value=current;
        if(url)navigate(url);
      });
      nav.append(choice);
    }
    document.querySelector('.sidebar').append(nav);
    viewState=state.view;viewDraft=null;viewSearch='';viewQuery=null;
    if(viewState){viewState.definition.joins||=[];viewState.definition.query.filters||=[];}
    viewSources=viewState?.sources||[];
    if(state.new_view){
      viewSources=await Promise.all(state.collections.map(c=>request('/collections/'+c.id,undefined,'GET')));
      if(!viewSources.length){message(t('Create a collection before adding a view.'));return;}
      const c=viewSources[0];viewState={id:'',name:'',revision:0,definition:{primary:c.id,joins:[],columns:c.fields.map(f=>({field:c.id+'.'+f.id,label:f.label})),query:emptyQuery()}};
      viewState.definition.query.columns=[];viewDraft=structuredClone(viewState);dirty=false;viewEditorMain();
    }else await viewBrowse();
  }
  async function openViewEditor(){
    viewSources=await Promise.all(JSON.parse($('collections-state').dataset.state).collections.map(c=>request('/collections/'+c.id,undefined,'GET')));
    viewDraft=structuredClone(viewState);
    if(viewQuery)viewDraft.definition.query=structuredClone(viewQuery);
    viewDraft.definition.query.search=viewSearch;viewTab='joins';viewEditorMain();
  }
  function viewHeading(title,sub,buttons){
    document.querySelector('h1').textContent=title;
    const heading=document.querySelector('.page-heading');
    let p=heading.querySelector('p');if(!p){p=el('p');heading.firstElementChild.append(p);}p.textContent=sub;
    $('heading-actions').replaceChildren(...buttons);
  }
  async function viewBrowse(){
    viewDraft=null;dirty=false;
    const d=viewState.definition;
    viewHeading(viewState.name,t('Read-only view')+' · '+viewState.sources.map(c=>c.name).join(' · '),[
      action('transfer',t('Export'),viewExport),action('settings',t('Edit view'),openViewEditor,true)]);
    const content=$('collections-content');content.replaceChildren();
    const tools=el('div',null,{className:'query-panel view-tools'}),search=input(viewSearch,{placeholder:t('Search visible columns'),maxLength:512});
    search.setAttribute('aria-label',t('Search visible columns'));
    const searchFn=async()=>{viewSearch=search.value;await viewLoad();};
    search.addEventListener('keydown',e=>{if(e.key==='Enter'){e.preventDefault();run(searchFn);}});
    tools.append(search,action('search',t('Search'),searchFn),action('filter',t('Filter'),()=>viewFilter(false)),action('sort',t('Sort'),()=>viewFilter(true)));
    const info=el('p',null,{id:'view-count'}),result=el('div',null,{id:'view-results'}),next=button(t('Next 50 records'),()=>viewLoad(viewPage.next));next.id='view-next';next.hidden=true;
    content.append(tools,info,result,next);await viewLoad();
  }
  async function viewLoad(cursor='',preview=false){
    const d=structuredClone(viewDraft?.definition||viewState.definition);
    if(!viewDraft){d.query=structuredClone(viewQuery||d.query);d.query.search=viewSearch;}
    const draft=viewDraft,state=viewState,stamp=encode(d);
    const p=await request('/views/query',{...viewPayload(d),cursor});
    if(draft!==viewDraft||state!==viewState||(draft&&stamp!==encode(draft.definition)))return;
    viewPage=p;
    const result=$('view-results');if(!result)return;result.replaceChildren();
    if($('view-count'))$('view-count').textContent=t(preview?'Preview':'Rows')+' · '+p.count;
    const wrap=el('div',null,{className:'table-scroll',tabIndex:0});wrap.setAttribute('aria-label',t('View results'));
    const table=el('table'),head=table.createTHead().insertRow(),body=table.createTBody();
    for(const f of p.fields)head.append(el('th',f.label,{scope:'col'}));
    for(const record of p.records.slice(0,preview?3:50)){
      const tr=body.insertRow();if(!preview){
        tr.tabIndex=0;tr.dataset.record=record.id;tr.setAttribute('aria-label',t('Open record'));
        const open=()=>inspectRecord(p.fields,record,p.sources[record.id]);tr.addEventListener('click',e=>{if(!e.target.closest('a,button'))run(open);});
        tr.addEventListener('keydown',e=>{if(e.target===tr&&(e.key==='Enter'||e.key===' ')){e.preventDefault();run(open);}});
      }
      for(const f of p.fields)tr.append(resultCell(f,record,'—'));
    }
    wrap.append(table);result.append(wrap);
    if(!p.records.length)result.append(el('p',t('No records match this query.'),{className:'empty'}));
    if($('view-next'))$('view-next').hidden=!p.next||preview;
  }
  async function viewRecords(record,ids){
    openEditor(t('Source records'),root=>{
      sourceKeys(viewState.definition).forEach((cid,i)=>{
        const c=viewSources.find(c=>c.id===cid),section=el('div',null,{className:'source-record'});
        section.append(el('h3',c.name));if(!ids[i])section.append(el('p',t('No match')));
        else section.append(button(t('Edit record'),async()=>{
          collection=await request('/collections/'+cid,undefined,'GET');
          const r=await request('/collections/'+cid+'/records/'+ids[i],undefined,'GET');
          pristineClose();
          document.addEventListener('htmx:afterSettle',()=>recordEditor(r),{once:true});
          navigate('/collections/'+cid);
        }));
        root.append(section);
      });
    },async()=>pristineClose(),t('Close'));
  }
  function viewFilter(sort){
    const q=structuredClone(viewQuery||viewState.definition.query);q.columns||=[];q.filters||=[];
    const apply=async updated=>{viewQuery=updated;viewQuery.columns=[];await viewLoad();};
    (sort?sortEditor:filterEditor)({fields:allViewFields(viewState.definition)},q,apply);
  }
  async function viewExport(){
    openEditor(t('Export'),root=>{
      root.append(el('p',t('Download the visible columns in their current order.')));
      for(const format of ['csv','json'])root.append(button(t(format==='csv'?'Download CSV':'Download JSON'),async()=>{
        const d=structuredClone(viewState.definition);d.query=structuredClone(viewQuery||d.query);d.query.search=viewSearch;
        const blob=await request('/views/export',{...viewPayload(d),format},'POST',true);
        const a=el('a',null,{href:URL.createObjectURL(blob),download:'collections.'+format});a.click();setTimeout(()=>URL.revokeObjectURL(a.href),1000);
      }));
    },async()=>pristineClose(),t('Close'));
  }
  function viewEditorMain(){
    const d=viewDraft.definition;
    viewHeading(t(viewState.id?'Edit view':'Create view'),'',[
      button(t('Cancel'),()=>navigate(viewState.id?'/views/'+viewState.id:'/collections')),
      action('save',t('Save view'),async()=>{
        const result=await request('/views'+(viewState.id?'/'+viewState.id:''),viewPayload(d),viewState.id?'PATCH':'POST');
        dirty=false;viewDraft=null;navigate('/views/'+result.id);
      },true)]);
    const content=$('collections-content');content.replaceChildren();
    const panel=el('div',null,{className:'query-panel view-editor'});
    const settings=el('div',null,{className:'view-settings'});
    const name=input(viewDraft.name,{maxLength:100,required:true});
    name.addEventListener('input',()=>{viewDraft.name=name.value;dirty=true;});
    const primary=select(viewSources.map(c=>[c.id,c.name]),d.primary);
    primary.addEventListener('change',()=>{const c=viewSources.find(c=>c.id===primary.value);Object.assign(d,{primary:c.id,joins:[],columns:c.fields.map(f=>({field:c.id+'.'+f.id,label:f.label})),query:emptyQuery()});dirty=true;viewEditorMain();});
    settings.append(label(t('View name'),name),label(t('Primary collection'),primary));panel.append(settings);
    const tabs=el('div',null,{className:'view-tabs'});
    for(const tab of ['joins','columns']){const b=action(tab==='joins'?'join':'columns',t(tab==='joins'?'Joins':'Columns'),()=>{viewTab=tab;viewEditorMain();});b.setAttribute('aria-pressed',String(tab===viewTab));tabs.append(b);}panel.append(tabs);
    if(viewTab==='joins'){
      d.joins.forEach((j,i)=>{
        const row=el('div',null,{className:'view-join'});
        const before=[d.primary,...d.joins.slice(0,i).map(j=>j.collection)];
        const all=allViewFields(d),fromFields=all.filter(f=>before.includes(f.id.split('.')[0])&&!['enum','json'].includes(f.type));
        const type=select([['left',t('Left join')],['inner',t('Inner join')]],j.type);
        const from=select(fromFields.map(f=>[f.id,f.label]),j.left);
        const targetFields=all.filter(f=>f.id.split('.')[0]===j.collection&&f.type===all.find(f=>f.id===j.left)?.type);
        const to=select(targetFields.map(f=>[f.id,f.label]),j.right);
        for(const [control,key] of [[type,'type'],[from,'left'],[to,'right']])control.addEventListener('change',()=>{j[key]=control.value;if(key==='left'){j.right=all.find(f=>f.id.split('.')[0]===j.collection&&f.type===all.find(x=>x.id===j.left).type)?.id||'';}dirty=true;viewEditorMain();});
        const remove=button('×',()=>{d.joins.splice(i);const allowed=sourceKeys(d);d.columns=d.columns.filter(c=>allowed.includes(c.field.split('.')[0]));d.query=emptyQuery();dirty=true;viewEditorMain();});remove.setAttribute('aria-label',t('Remove join'));
        row.append(label(t('Join type'),type),label(t('Source field'),from),el('span','=',{className:'view-equals'}),label(t('Matching field'),to),remove,
          el('p',t(j.type==='left'?'Keep all rows, even without a match.':'Keep only rows with a match.')));
        panel.append(row);
      });
      const remaining=viewSources.filter(c=>!sourceKeys(d).includes(c.id));
      const add=button(t('Add join'),()=>openEditor(t('Add join'),root=>{
        const choice=select(remaining.map(c=>[c.id,c.name]),remaining[0]?.id);root.append(label(t('Collection'),choice));
        saveEditor=async()=>{const c=viewSources.find(c=>c.id===choice.value),left=allViewFields(d).find(f=>!['enum','json'].includes(f.type)&&c.fields.some(x=>x.type===f.type));if(!left)throw Error(t('Choose fields with matching types.'));
          const right=c.fields.find(f=>f.type===left.type);d.joins.push({type:'left',collection:c.id,left:left.id,right:c.id+'.'+right.id});dirty=true;pristineClose();dirty=true;viewEditorMain();};
      },async()=>{},t('Add join')));add.disabled=!remaining.length||d.joins.length>=Number($('collections-state').dataset.maxJoins);panel.append(add);
    }else{
      d.columns.forEach((c,i)=>{
        const f=allViewFields(d).find(f=>f.id===c.field),row=el('div',null,{className:'view-column'});
        const grip=el('span','⠿',{draggable:true,className:'view-grip',title:t('Drag to reorder')});
        grip.addEventListener('dragstart',e=>e.dataTransfer.setData('text/plain',String(i)));
        row.addEventListener('dragover',e=>e.preventDefault());row.addEventListener('drop',e=>{e.preventDefault();const n=Number(e.dataTransfer.getData('text/plain'));if(Number.isInteger(n)&&n>=0&&n<d.columns.length){d.columns.splice(i,0,d.columns.splice(n,1)[0]);dirty=true;viewEditorMain();}});
        const alias=input(c.label,{maxLength:100});alias.setAttribute('aria-label',t('Column heading')+' · '+(f?.label||c.field));alias.addEventListener('input',()=>{c.label=alias.value;dirty=true;});
        const moves=el('div',null,{className:'view-moves'});
        for(const [text,delta] of [['↑',-1],['↓',1],['×',0]]){
          const b=button(text,()=>{if(delta)d.columns.splice(i+delta,0,d.columns.splice(i,1)[0]);else d.columns.splice(i,1);dirty=true;viewEditorMain();});
          b.setAttribute('aria-label',t(delta<0?'Move up':delta>0?'Move down':'Remove')+' · '+(f?.label||c.field));b.disabled=delta?i+delta<0||i+delta>=d.columns.length:d.columns.length===1;moves.append(b);
        }
        row.append(grip,el('span',f?.label||c.field),alias,moves);panel.append(row);
      });
      const rest=allViewFields(d).filter(f=>!d.columns.some(c=>c.field===f.id));
      const add=button(t('Add column'),()=>openEditor(t('Add column'),root=>{
        const choice=select(rest.map(f=>[f.id,f.label]),rest[0]?.id);root.append(label(t('Source field'),choice));
        saveEditor=async()=>{const f=rest.find(f=>f.id===choice.value);d.columns.push({field:f.id,label:f.label});pristineClose();dirty=true;viewEditorMain();};
      },async()=>{},t('Add column')));add.disabled=!rest.length||d.columns.length>=64;panel.append(add);
    }
    const footer=el('div',null,{className:'view-editor-footer'});
    footer.append(panel.lastElementChild);
    if(viewState.id){const remove=button(t('Delete view'),async()=>{
      if(!confirm(t('Delete this saved view?')))return;
      await request('/views/'+viewState.id,viewPayload(d),'DELETE');dirty=false;navigate('/collections');
    });remove.classList.add('view-danger');footer.append(remove);}panel.append(footer);
    content.append(panel,el('p','',{id:'view-count'}),el('div',null,{id:'view-results'}));
    const preview=button(t('Preview'),()=>viewLoad('',true));content.insertBefore(preview,$('view-count'));run(()=>viewLoad('',true));
  }

  function init(){
    viewDraft=null;viewState=null;$('main')?.classList.remove('relational');
    const node=$('collections-state');if(!node)return;rememberHistory();if(node===initializedNode)return;initializedNode=node;controller?.abort();controller=new AbortController();collection=JSON.parse(node.dataset.state).collection;messages=JSON.parse(node.dataset.messages);query=emptyQuery();selectedView='';dirty=false;editorDirty=false;activeRequest=false;
    $('close-editor').onclick=closeEditor;$('editor').addEventListener('cancel',e=>{e.preventDefault();closeEditor();});
    $('editor-form').addEventListener('input',()=>{dirty=true;editorDirty=true;});$('editor-form').addEventListener('change',()=>{dirty=true;editorDirty=true;});
    $('editor-form').addEventListener('submit',e=>{e.preventDefault();if(activeRequest)return;activeRequest=true;const submit=$('editor-actions').querySelector('[type=submit]');submit.disabled=true;run(saveEditor).finally(()=>{activeRequest=false;if(submit.isConnected)submit.disabled=false;});});
    $('reload-editor').onclick=()=>run(async()=>{if(reloadEditor)await reloadEditor();});
    document.body.dataset.ready='false';const state=JSON.parse(node.dataset.state);if(state.connection_screen){window.initCollectionsConnections(state,controller.signal);document.body.dataset.ready='true';}else if(state.view||state.new_view){run(async()=>{await renderView(state);document.body.dataset.ready='true';});}else if(collection){run(async()=>{await renderCollection();document.body.dataset.ready='true';});}else{
      $('heading-actions').replaceChildren(action('upload',t('Create from file'),collectionFromFile),action('add',t('Create collection'),newCollection,true));
      if(state.collections.length)$('view-actions').append(action('add',t('Create view'),()=>navigate('/views/new'),true));
      const grid=$('view-grid');
      for(const v of state.views)grid.append(viewLink(v));
      htmx.process(grid);
      document.body.dataset.ready='true';
    }
    document.documentElement.lang=node.dataset.language;
  }
  document.addEventListener('collections:connection-dirty',e=>{dirty=!!e.detail;});
  window.addEventListener('beforeunload',e=>{if(dirty||activeRequest){e.preventDefault();e.returnValue='';}});
  document.addEventListener('htmx:beforeRequest',e=>{if(activeRequest){e.preventDefault();message(t('Wait for the current change to finish.'),true);return;}if(dirty&&!confirm(t('Discard unsaved changes?'))){e.preventDefault();return;}dirty=false;});
  document.addEventListener('htmx:afterSwap',e=>{if(e.detail.target?.id==='collections-app'){init();$('main')?.focus();document.title=document.querySelector('h1').textContent+' · '+t('Collections')+' · Razzie Cloud';}});
  document.addEventListener('htmx:historyRestore',()=>{init();$('main')?.focus();document.title=document.querySelector('h1').textContent+' · '+t('Collections')+' · Razzie Cloud';});
  document.addEventListener('htmx:afterSettle',rememberHistory);
  window.addEventListener('popstate',e=>{if((dirty||activeRequest)&&!confirm(t('Discard unsaved changes?'))){e.stopImmediatePropagation();history.pushState(currentHistory,'',currentURL);return;}dirty=false;editorDirty=false;},true);
  document.addEventListener('htmx:beforeSwap',e=>{if(e.detail.xhr.status>=400){e.detail.shouldSwap=false;let error=t('Collections could not load or save this change. Try again.');try{error=JSON.parse(e.detail.xhr.responseText).error||error;}catch{}message(error);}});
  document.addEventListener('DOMContentLoaded',init);
})();
