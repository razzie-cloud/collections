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
    add:'M12 5v14M5 12h14',
    schema:'M4 5h16v14H4zM4 10h16M10 10v9M15 10v9',
    settings:'M3 7h3m4 0h11M3 17h11m4 0h3M6 4h4v6H6zM14 14h4v6h-4z',
    search:'M18 10a7.5 7.5 0 1 1-15 0 7.5 7.5 0 0 1 15 0Zm-2 5.5 5 5',
    filter:'M3 5h18l-7 8v5l-4 2v-7z',
    sort:'M7 4v16m-4-4 4 4 4-4M13 5h8m-8 5h6m-6 5h4',
    save:'M5 3h12l4 4v14H3V3zM8 3v6h8V3M8 21v-7h8v7',
    transfer:'M7 20V4m-4 4 4-4 4 4m6-4v16m-4-4 4 4 4-4',
    reset:'M4 4v6h6M4 10a8.5 8.5 0 1 1 1 7'
  };
  function action(icon, text, fn, primary=false) {
    const b=button(text,fn,!primary);
    const svg=document.createElementNS('http://www.w3.org/2000/svg','svg');
    const path=document.createElementNS(svg.namespaceURI,'path');
    path.setAttribute('d',paths[icon]);
    svg.setAttribute('viewBox','0 0 24 24');
    svg.setAttribute('aria-hidden','true');
    svg.classList.add('icon');
    svg.append(path);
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
      if(response.status===409)$('reload-editor').hidden=false;
      for(const [id,error] of Object.entries(data.fields||{})){const n=document.querySelector('[data-error="'+CSS.escape(id)+'"]');if(n)n.textContent=error;}
      const e=new Error(data.error);e.status=response.status;throw e;}
    return download?response.blob():response.json();
  }
  async function run(fn){try{await fn();}catch(e){if(e.name!=='AbortError')message(e instanceof TypeError?t('Collections could not load or save this change. Try again.'):e.message||t('Collections could not load or save this change. Try again.'),$('editor')?.open);}}
  function navigate(url){if(dirty&&!confirm(t('Discard unsaved changes?')))return;dirty=false;editorDirty=false;htmx.ajax('GET',url,{target:'#collections-app',swap:'outerHTML'});}
  function closeEditor(){if(editorDirty&&!confirm(t('Discard unsaved changes?')))return;editorDirty=false;dirty=false;$('editor').close();}
  function openEditor(title,render,save,saveText=t('Save changes')) {
    $('editor-title').textContent=title;$('editor-fields').replaceChildren();$('editor-feedback').textContent='';$('reload-editor').hidden=true;$('editor-actions').replaceChildren(button(t('Cancel'),closeEditor));
    const submit=el('button',saveText,{type:'submit'});$('editor-actions').append(submit);saveEditor=save;reloadEditor=null;render($('editor-fields'));
    editorDirty=false;dirty=false;$('editor').showModal();$('editor-form').scrollTop=0;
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
        if(preview.broken_views.length)summary.append(el('p',t('Update or remove saved views that reference these fields.')+' '+preview.broken_views.map(id=>collection.views.find(v=>v.id===id)?.name||id).join(', ')));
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
    for(const r of p.records){const tr=el('tr',null,{tabIndex:0});tr.dataset.record=r.id;tr.setAttribute('aria-label',t('Open record')+' '+r.id);const open=async()=>{const record=await request('/collections/'+collection.id+'/records/'+r.id,undefined,'GET');recordEditor(record);};tr.addEventListener('click',e=>{if(!e.target.closest('a,button'))run(open);});tr.addEventListener('keydown',e=>{if(e.target===tr&&(e.key==='Enter'||e.key===' ')){e.preventDefault();run(open);}});
      for(const f of fields){const td=el('td'),value=r.values[f.id];td.dataset.type=value==null?'missing':f.type;if(f.type==='url'&&typeof value==='string'){const a=el('a',value,{href:value,target:'_blank',rel:'noopener noreferrer'});td.append(a);}else td.textContent=display(f,value,r);td.title=display(f,value,r);tr.append(td);}tbody.append(tr);
    }table.append(tbody);container.append(table);$('empty-result').hidden=p.records.length>0;$('empty-result').textContent=collection.row_count===0?t('This collection is empty. Add or import a record.'):t('No records match this query.');$('next-page').hidden=!next;dirty=false;
  }
  function filterEditor(){let rows,columns;openEditor(t('Filter and columns'),root=>{
    rows=el('div');root.append(rows);const add=(filter={field:collection.fields[0].id,op:'eq',value:''})=>{
      const row=el('div',null,{className:'filter-row'});const field=select(collection.fields.map(f=>[f.id,f.label]),filter.field);const op=select([['eq',t('Equals')],['missing',t('Is missing')],['contains',t('Contains text')],['lt',t('Less than')],['lte',t('At most')],['gt',t('Greater than')],['gte',t('At least')]],filter.op);
      const updateOps=()=>{const f=collection.fields.find(f=>f.id===field.value);for(const n of op.options)n.disabled=!(n.value==='missing'||(f.type!=='json'&&n.value==='eq')||(f.type==='text'&&n.value==='contains')||(['number','date'].includes(f.type)&&['lt','lte','gt','gte'].includes(n.value)));if(op.selectedOptions[0].disabled)op.value=f.type==='json'?'missing':'eq';};updateOps();let control=fieldControl(collection.fields.find(f=>f.id===field.value),filter.value);const valueLabel=label(t('Value'),control);row.append(label(t('Field'),field),label(t('Operator'),op),valueLabel,button(t('Remove'),()=>row.remove()));rows.append(row);
      const update=()=>{const f=collection.fields.find(f=>f.id===field.value),next=fieldControl(f,null);control.replaceWith(next);control=next;control.disabled=op.value==='missing';};field.addEventListener('change',()=>{updateOps();update();});op.addEventListener('change',()=>{control.disabled=op.value==='missing';});control.disabled=op.value==='missing';
      row.read=()=>{const f=collection.fields.find(f=>f.id===field.value);return {field:f.id,op:op.value,...(op.value==='missing'?{}:{value:valueOf(f,control)})};};
    };for(const f of query.filters)add(f);root.append(button(t('Add filter'),()=>add()),el('h3',t('Visible columns')));columns=el('div',null,{className:'column-options'});for(const f of collection.fields){const c=input('',{type:'checkbox',checked:!query.columns.length||query.columns.includes(f.id)});c.dataset.column=f.id;columns.append(label(f.label,c));}root.append(columns);
    },async()=>{query.filters=[...rows.children].map(r=>r.read());query.columns=[...columns.querySelectorAll('input:checked')].map(n=>n.dataset.column);if(!query.columns.length)throw new Error(t('Choose at least one column.'));pristineClose();await loadTable();},t('Apply filters'));}
  function sortEditor(){let field,direction;openEditor(t('Sort'),root=>{field=select([['',t('Last updated')],...collection.fields.filter(f=>f.type!=='json').map(f=>[f.id,f.label])],query.sort.field);direction=select([['desc',t('Descending')],['asc',t('Ascending')]],query.sort.desc?'desc':'asc');root.append(label(t('Sort field'),field),label(t('Direction'),direction));},async()=>{query.sort={field:field.value,desc:direction.value==='desc'};pristineClose();await loadTable();},t('Apply sort'));}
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
  function uploadFile(path,file,metadata){
    if(!file)throw new Error(t('Choose a CSV or JSON file.'));
    if(file.size>5*1024*1024)throw new Error(t('The request is too large.'));
    const form=new FormData();
    form.append('file',file);
    form.append('metadata',JSON.stringify(metadata));
    return request(path,form);
  }
  function importReview(review,preview,fields){
    review.replaceChildren(el('p',t('Records to append:')+' '+preview.rows));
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
        el('p',t('Import up to 1,000 records in a UTF-8 file of at most 5 MiB. CSV uses \\N for unset, \\0 for null and doubles a leading backslash.')));
      file=filePicker(root);
      root.append(label(t('Collection name'),name),review);
      $('editor-actions').querySelector('[type=submit]').disabled=true;
      name.addEventListener('input',()=>{requestID=crypto.randomUUID();});
      file.addEventListener('change',()=>run(previewFile));
    },async()=>{
      if(!preview?.valid||!validateForm())return;
      const c=await uploadFile('/collections/new/import/apply',file.files[0],{
        name:name.value.trim(),format,request_id:requestID,file_digest:preview.file_digest
      });
      pristineClose();navigate('/collections/'+c.id);
    },t('Create collection'));
    reloadEditor=previewFile;
  }
  function transferEditor(){let file,format,mappings,preview,review,requestID=crypto.randomUUID(),apply,scope;const chosen=new Map();
    const invalidate=()=>{preview=null;apply.disabled=true;requestID=crypto.randomUUID();};
    const metadata=()=>({request_id:requestID,schema_revision:collection.schema_revision,format:format.value,mapping:Object.fromEntries(chosen),file_digest:preview?.file_digest||''});
    const upload=action=>uploadFile('/collections/'+collection.id+'/import/'+action,file.files[0],metadata());
    openEditor(t('Import / Export'),root=>{
      root.append(el('h3',t('Append records')),el('p',t('Import up to 1,000 records in a UTF-8 file of at most 5 MiB. CSV uses \\N for unset, \\0 for null and doubles a leading backslash.')));
      file=filePicker(root);format=select([['csv',t('CSV')],['json',t('JSON')]],'csv');file.addEventListener('change',()=>{chosen.clear();mappings.replaceChildren();invalidate();});format.addEventListener('change',invalidate);
      mappings=el('div');review=el('div');root.append(file,label(t('Format'),format),mappings,button(t('Preview import'),async()=>{
        preview=await upload('preview');mappings.replaceChildren();for(const key of preview.keys||[]){const guess=collection.fields.find(f=>f.id===key||f.label===key);const mapping=select([['',t('Ignore column')],...collection.fields.map(f=>[f.id,f.label])],chosen.get(key)??guess?.id??'');if(guess&&!chosen.has(key))chosen.set(key,guess.id);mapping.addEventListener('change',()=>{chosen.set(key,mapping.value);invalidate();});mappings.append(label(key,mapping));}
        importReview(review,preview,collection.fields);apply.disabled=!preview.valid;
      }),review,el('hr'),el('h3',t('Export records')),el('p',t('CSV neutralizes formula-like text with an apostrophe. Use JSON for exact transfer.')));
      scope=select([['filtered',t('Current filtered set')],['whole',t('Whole collection')]],'filtered');root.append(label(t('Export scope'),scope));const tools=el('div',null,{className:'toolbar'});
      for(const format of ['json','csv'])tools.append(button(format==='json'?t('Download JSON'):t('Download CSV'),async()=>{
        const blob=await request('/collections/'+collection.id+'/export',{schema_revision:collection.schema_revision,query:scope.value==='whole'?emptyQuery():query,cursor:'',format},'POST',true);const url=URL.createObjectURL(blob),a=el('a',null,{href:url,download:'collections.'+format});document.body.append(a);a.click();a.remove();setTimeout(()=>URL.revokeObjectURL(url),1000);
      }));root.append(tools);
    },async()=>{if(!preview?.valid)return;await upload('apply');pristineClose();await refreshCollection();await loadTable();},t('Append reviewed records'));apply=$('editor-actions').querySelector('[type=submit]');apply.disabled=true;reloadEditor=async()=>{await refreshCollection();invalidate();message(t('Saved revisions reloaded. Request a new preview.'),true);};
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
  function init(){
    const node=$('collections-state');if(!node)return;rememberHistory();if(node===initializedNode)return;initializedNode=node;controller?.abort();controller=new AbortController();collection=JSON.parse(node.dataset.state).collection;messages=JSON.parse(node.dataset.messages);query=emptyQuery();selectedView='';dirty=false;editorDirty=false;activeRequest=false;
    $('close-editor').onclick=closeEditor;$('editor').addEventListener('cancel',e=>{e.preventDefault();closeEditor();});
    $('editor-form').addEventListener('input',()=>{dirty=true;editorDirty=true;});$('editor-form').addEventListener('change',()=>{dirty=true;editorDirty=true;});
    $('editor-form').addEventListener('submit',e=>{e.preventDefault();if(activeRequest)return;activeRequest=true;const submit=$('editor-actions').querySelector('[type=submit]');submit.disabled=true;run(saveEditor).finally(()=>{activeRequest=false;if(submit.isConnected)submit.disabled=false;});});
    $('reload-editor').onclick=()=>run(async()=>{if(reloadEditor)await reloadEditor();});
    document.body.dataset.ready='false';if(collection){run(async()=>{await renderCollection();document.body.dataset.ready='true';});}else{
      $('heading-actions').replaceChildren(action('upload',t('Create from file'),collectionFromFile),action('add',t('Create collection'),newCollection,true));
      document.body.dataset.ready='true';
    }
    document.documentElement.lang=node.dataset.language;
  }
  window.addEventListener('beforeunload',e=>{if(dirty||activeRequest){e.preventDefault();e.returnValue='';}});
  document.addEventListener('htmx:beforeRequest',e=>{if(activeRequest){e.preventDefault();message(t('Wait for the current change to finish.'),true);return;}if(dirty&&!confirm(t('Discard unsaved changes?'))){e.preventDefault();return;}dirty=false;});
  document.addEventListener('htmx:afterSwap',e=>{if(e.detail.target?.id==='collections-app'){init();$('main')?.focus();document.title=document.querySelector('h1').textContent+' · '+t('Collections')+' · Razzie Cloud';}});
  document.addEventListener('htmx:historyRestore',()=>{init();$('main')?.focus();document.title=document.querySelector('h1').textContent+' · '+t('Collections')+' · Razzie Cloud';});
  document.addEventListener('htmx:afterSettle',rememberHistory);
  window.addEventListener('popstate',e=>{if((dirty||activeRequest)&&!confirm(t('Discard unsaved changes?'))){e.stopImmediatePropagation();history.pushState(currentHistory,'',currentURL);return;}dirty=false;editorDirty=false;},true);
  document.addEventListener('htmx:beforeSwap',e=>{if(e.detail.xhr.status>=400){e.detail.shouldSwap=false;let error=t('Collections could not load or save this change. Try again.');try{error=JSON.parse(e.detail.xhr.responseText).error||error;}catch{}message(error);}});
  document.addEventListener('DOMContentLoaded',init);
})();
