(() => {
  'use strict';
  const $ = sel => document.querySelector(sel);
  const root = document.documentElement;
  const dialog = $('dialog');
  const main = $('#main');
  const langs = ['en', ...Object.keys(catalogs)];
  const preferred = new URLSearchParams(location.search).get('lang') || navigator.language.split('-')[0];
  root.lang = langs.includes(preferred) ? preferred : 'en';
  const t = key => catalogs[root.lang]?.[key] ?? key;
  const esc = value => String(value).replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('"', '&quot;');
  const paths = {
    table:'M3 4h18v16H3zM3 10h18M3 15h18M10 10v10',
    overview:'M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z',
    eye:'M2 12Q12 -3 22 12Q12 27 2 12ZM15 12a3 3 0 1 1-6 0 3 3 0 0 1 6 0',
    lock:'M5 10h14v11H5zM8 10V7a4 4 0 0 1 8 0v3M12 14v3',
    add:'M5 12h14M12 5v14', close:'M6 6l12 12M6 18 18 6',
    edit:'M4 16 16 4q2-2 4 0t0 4L8 20l-5 1zM14 6l4 4',
    down:'M12 4v16m-6-6 6 6 6-6', up:'M12 20V4m-6 6 6-6 6 6', next:'m9 6 6 6-6 6',
    export:'M12 3v12m-5-5 5 5 5-5M4 15v5h16v-5',
    search:'M18 10a7.5 7.5 0 1 1-15 0 7.5 7.5 0 1 1 15 0M16 16l5 5',
    filter:'M3 5h18l-7 8v5l-4 2v-7z', sort:'M8 4v16m-4-4 4 4 4-4M13 5h8M13 9h6M13 13h4',
    join:'M15 12a7 7 0 1 1-14 0 7 7 0 1 1 14 0M23 12a7 7 0 1 1-14 0 7 7 0 1 1 14 0',
    columns:'M3 4h18v16H3zM9 4v16M15 4v16',
    check:'m4 12 5 5L20 6', trash:'M3 6h18M6 6l1 15h10l1-15M9 6V3h6v3M10 10v7m4-7v7',
    grip:'M9 5h.1M15 5h.1M9 12h.1M15 12h.1M9 19h.1M15 19h.1',
    reset:'M4 4v6h6M4 10a8.5 8.5 0 1 1 1 7',
    moon:'M20 15A9 9 0 0 1 9 3a9 9 0 1 0 11 12',
    sun:'M17 12a5 5 0 1 0-10 0 5 5 0 0 0 10 0M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1 1m12 12 1 1M5 19l1-1M18 6l1-1'
  };
  const icon = key => `<svg class="icon icon-${key}" viewBox="0 0 24 24" aria-hidden="true"><path d="${paths[key]}"/></svg>`;
  const btn = (act, label, glyph='', style='secondary outline', attrs='') =>
    `<button data-act="${act}" class="${style}" ${attrs}>${glyph ? icon(glyph) : ''}${t(label)}</button>`;
  const small = (act, label, glyph, disabled=false) =>
    btn(act,'',glyph,'mini secondary outline',`title="${esc(label)}" aria-label="${esc(label)}" ${disabled?'disabled':''}`);
  const options = (values, selected, title=x=>x) => values.map(v=>
    `<option value="${esc(v)}" ${selected===v?'selected':''}>${esc(title(v))}</option>`).join('');
  const select = (id, label, values, selected, title) =>
    `<label>${t(label)}<select data-change="${id}">${options(values,selected,title)}</select></label>`;

  // Fixture labels and records are user data. Keep them literal in both languages.
  const data = {};
  function sample(name, fields, rows) {
    data[name] = rows.map(row => Object.fromEntries(fields.map((f,i)=>[name+'.'+f, row[i]])));
  }
  sample('Orders',['Order','Date','Customer ID','SKU','Status','Total'],[
    ['#1048','2026-12-16',11,'KB','Shipped',129],
    ['#1047','2026-12-16',12,'MS','Processing',65],
    ['#1046','2026-12-15',99,'HD','Delivered',89],
    ['#1045','2026-12-15',13,'DS','Processing',145],
    ['#1044','2026-12-14',14,'MN','Shipped',319],
    ['#1043','2026-12-13',15,'KB','Delivered',129],
    ['#1042','2026-12-12',11,'WC','Delivered',79],
    ['#1041','2026-12-12',16,'MS','Shipped',65],
    ['#1040','2026-12-11',12,'DS','Delivered',145],
    ['#1039','2026-12-10',14,'HD','Delivered',89]
  ]);
  sample('Customers',['Customer ID','Name','Country'],[
    [11,'Eszter Kiss','Hungary'],[12,'Jonas Weber','Germany'],[13,'Sofia Rossi','Italy'],
    [14,'Márk Tóth','Hungary'],[15,'Alice Grant','Ireland'],[16,'Nina Bauer','Austria']
  ]);
  sample('Products',['SKU','Name','Supplier ID'],[
    ['KB','Mechanical keyboard',1],['MS','Wireless mouse',1],['HD','USB-C hub',2],
    ['DS','Docking station',2],['MN','27″ monitor',3],['WC','HD webcam',3]
  ]);
  sample('Suppliers',['Supplier ID','Name'],[[1,'Keyform'],[2,'Dockworks'],[3,'Luma']]);
  const customers = {type:'Left join', target:'Customers', from:'Orders.Customer ID', to:'Customers.Customer ID'};
  const products = {type:'Inner join', target:'Products', from:'Orders.SKU', to:'Products.SKU'};
  const field = key => key.split('.')[1];
  const source = key => key.split('.')[0];
  const keys = name => Object.keys(data[name][0]);
  const sources = v => [v.base, ...v.joins.map(j=>j.target)];
  const fields = v => sources(v).flatMap(keys);
  const column = (key, name=field(key)) => ({key,name});
  const baseView = name => ({name,base:name,joins:[],cols:keys(name).map(k=>column(k)),filter:null,sort:null});
  const views = {
    orders:{...baseView('Orders'),name:'Order overview',joins:[customers, products],
      cols:[column('Orders.Order'),column('Customers.Name','Customer'),column('Products.Name','Product'),
        column('Customers.Country'),column('Orders.Date'),column('Orders.Status'),column('Orders.Total','Total (€)')],
      sort:{key:'Orders.Order',desc:true}},
    shipments:{...baseView('Orders'),name:'Open shipments',joins:[{...customers,type:'Inner join'}],
      cols:[column('Orders.Order'),column('Customers.Name','Customer'),column('Customers.Country'),column('Orders.Status')],
      filter:{key:'Orders.Status',value:'Shipped'}},
    inventory:{...baseView('Products'),name:'Product catalog',
      joins:[{type:'Left join',target:'Suppliers',from:'Products.Supplier ID',to:'Suppliers.Supplier ID'}],
      cols:[column('Products.SKU'),column('Products.Name','Product'),column('Suppliers.Name','Supplier')]}
  };
  let id, tab, draft, current, search='', message='', dragged, pending;
  function rows(v) {
    let result=data[v.base].slice();
    for(const j of v.joins) {
      result=result.flatMap(row=>{
        const matches=data[j.target].filter(other=>row[j.from]!=null && row[j.from]===other[j.to]);
        return !matches.length && j.type==='Left join' ? [row] : matches.map(m=>({...row,...m}));
      });
    }
    if(v.filter) result=result.filter(r=>String(r[v.filter.key])===v.filter.value);
    if(v.sort) {
      const k=v.sort.key;
      result.sort((a,b)=>a[k]==null ? Number(b[k]!=null) : b[k]==null ? -1 :
        (v.sort.desc?-1:1)*String(a[k]).localeCompare(String(b[k]),root.lang,{numeric:true}));
    }
    return result.filter(r=>!search || v.cols.some(c=>String(r[c.key]??'').toLowerCase().includes(search.toLowerCase())));
  }

  function cell(row,k) {
    const value=row[k];
    if(value==null) return `<span class="missing" title="${t('No match')}">—</span>`;
    if(k==='Orders.Status') return `<span class="state ${value}">${value}</span>`;
    if(k==='Orders.Total') return value.toLocaleString(root.lang,{minimumFractionDigits:2});
    if(k==='Orders.Date') return new Date(value).toLocaleDateString(root.lang,{dateStyle:'medium',timeZone:'UTC'});
    return esc(value);
  }
  function table(v,preview=false) {
    const result=rows(v);
    const head=v.cols.map(({key,name})=>`<th data-col="${key}">${esc(name||field(key))}${v.sort?.key===key?icon(v.sort.desc?'down':'up'):''}</th>`).join('');
    const body=result.slice(0,preview?3:Infinity).map((row,i)=>`<tr ${preview?'':`data-record="${i}" tabindex="0"`}>
      ${v.cols.map(c=>`<td data-col="${c.key}">${cell(row,c.key)}</td>`).join('')}
      ${preview?'':`<td>${icon('next')}</td>`}</tr>`).join('');
    return `<div class="table-info">${preview?`<h2>${t('Preview')}</h2>`:''}
      <span>${t('Rows')} · ${result.length}</span></div>
      <div class="table-scroll" tabindex="0"><table><thead><tr>${head}${preview?'':`<th aria-label="${t('Source records')}"></th>`}</tr></thead>
      <tbody>${body}</tbody></table>${!body?`<p class="no-match">${t('No records match this query.')}</p>`:''}</div>`;
  }
  function shell() {
    const dark=root.dataset.theme==='dark';
    $('.skip').textContent=t('Skip to content');
    $('.service-name').textContent=t('Collections');
    $('.identity').setAttribute('aria-label',t('Signed-in account'));
    $('.account-link').title=t('Manage your account');
    $('#preview').innerHTML=`<strong>${t('Design preview')}</strong><span>${t('Sample data · Reload to reset')}</span>
      ${btn('language',root.lang==='en'?'Magyar':'English','','plain')}
      ${btn('theme',dark?'Light mode':'Dark mode',dark?'sun':'moon','plain')}`;
    const link=(key,label,glyph)=>`<li><a href="#${key}" ${id===key?'aria-current="page"':''}>${icon(glyph)}<span>${esc(label)}</span></a></li>`;
    $('.sidebar').innerHTML=`<nav aria-label="${t('Collections')}"><p class="eyebrow">${t('Collections')}</p><ul>
      ${link('overview',t('Overview'),'overview')}${Object.keys(data).map(k=>link(k,k,'table')).join('')}</ul></nav>
      <nav aria-label="${t('Views')}"><p class="eyebrow">${t('Views')}</p><ul>
      ${Object.entries(views).map(([k,v])=>link(k,v.name,'eye')).join('')}
      ${Object.keys(data).length?link('new',t('New view'),'add'):''}</ul></nav>`;
    const names={overview:t('Overview'),new:t('New view'),...Object.fromEntries(Object.entries(views).map(([k,v])=>[k,v.name]))};
    const choose=(label,items)=>`<select aria-label="${t(label)}" data-change="navigate" class="${items.includes(id)?'active':''}">
      <option disabled ${items.includes(id)?'':'selected'}>${t(label)}</option>
      ${options(items,id,k=>names[k]||k)}</select>`;
    $('.sidebar').insertAdjacentHTML('beforeend',`<div class="mobile-nav">
      ${choose('Collections',['overview',...Object.keys(data)])}
      ${choose('Views',[...Object.keys(views),...(Object.keys(data).length?['new']:[])])}</div>`);
  }
  function heading(title,sub,actions) {
    document.title=title+' · '+t('Collections')+' · Razzie Cloud';
    return `<div class="page-heading"><div><h1>${esc(title)}</h1>${sub?`<p class="sub">${sub}</p>`:''}</div>
      <div class="toolbar">${actions}</div></div>`;
  }
  function overview() {
    const card=(key,label,glyph,detail)=>`<a class="collection-card" href="#${key}">${icon(glyph)}
      <div><h2>${esc(label)}</h2><p>${detail}</p></div>${icon('next')}</a>`;
    return heading(t('Overview'),'',btn('new','New view','add','',Object.keys(data).length?'':'disabled'))+
      `<h2>${t('Collections')}</h2><div class="collection-grid">${Object.keys(data).map(k=>card(k,k,'table',t('Rows')+' · '+data[k].length)).join('')}</div>
      <h2>${t('Views')}</h2><div class="collection-grid">${Object.entries(views).map(([k,v])=>card(k,v.name,'eye',sources(v).join(' · '))).join('')}</div>`;
  }
  function browse() {
    const v=current;
    const sub=views[id]?'<span>'+icon('lock')+t('Read-only view')+'</span><span>'+sources(v).join(' · ')+'</span>':t('Records:')+' '+data[id].length;
    return heading(v.name,sub,btn('export','Export','export')+(views[id]?btn('edit','Edit view','edit',''):btn('delete','Delete collection','trash','secondary outline danger')))+
      `<div class="query-panel tools"><label class="find">${icon('search')}<input id="search" value="${esc(search)}" placeholder="${t('Search visible columns')}" aria-label="${t('Search visible columns')}"></label>
      ${btn('filter','Filter','filter','secondary outline'+(v.filter?' on':''))}
      ${btn('sort','Sort','sort','secondary outline'+(v.sort?' on':''))}
      ${small('reset',t('Reset query'),'reset')}</div>
      <div id="results">${table(v)}</div>`;
  }

  const remaining = v => Object.keys(data).filter(name=>!sources(v).includes(name));
  const types = key => key==='Orders.Date'?'date':typeof data[source(key)][0][key];
  function joinRow(j,i) {
    const before=[draft.base,...draft.joins.slice(0,i).map(x=>x.target)];
    return `<div class="join-row">
      <div class="join-type">
        <svg class="icon" viewBox="0 0 30 24" aria-hidden="true">
          ${j.type==='Left join'?'<circle cx="10" cy="12" r="9" class="selected"/>':'<path d="M15 4.52a9 9 0 0 1 0 14.96 9 9 0 0 1 0-14.96" class="selected"/>'}
          <circle cx="10" cy="12" r="9"/><circle cx="20" cy="12" r="9"/></svg>${select('type:'+i,'Join type',['Left join','Inner join'],j.type,t)}</div>
      ${select('from:'+i,'Source field',before.flatMap(keys).filter(k=>keys(j.target).some(f=>types(f)===types(k))),j.from)}
      <span class="equals">=</span>
      ${select('to:'+i,'Matching field',keys(j.target).filter(k=>types(k)===types(j.from)),j.to)}
      ${small('unjoin:'+i,t('Remove join')+' · '+j.target,'close')}
      <p>${j.type==='Left join'?t('Keep all rows, even without a match in'):t('Keep only rows with a match in')} <strong>${j.target}</strong>.</p>
    </div>`;
  }
  function columnRow(c,i) {
    return `<div class="column-row" data-index="${i}">
      <span class="handle" draggable="true" title="${t('Drag to reorder')}">${icon('grip')}</span>
      <span class="field-name">${source(c.key)}<b>·</b>${field(c.key)}</span>
      <input data-alias="${i}" maxlength="60" aria-label="${t('Column heading')} · ${c.key}" value="${esc(c.name)}" placeholder="${field(c.key)}">
      <div class="moves">${small('up:'+i,t('Move up')+' · '+c.key,'up',!i)}
      ${small('down:'+i,t('Move down')+' · '+c.key,'down',i===draft.cols.length-1)}
      ${small('remove:'+i,t('Remove')+' · '+c.key,'close',draft.cols.length===1)}</div></div>`;
  }
  function editor() {
    const v=draft;
    const joins=tab==='joins';
    const tabs=`<div class="tabs">${btn('joins','Joins','join','plain',`aria-pressed="${joins}"`)}
      ${btn('columns','Columns','columns','plain',`aria-pressed="${!joins}"`)}</div>`;
    const actions=btn('cancel','Cancel')+btn('save','Save view','check','');
    return heading(t(id==='new'?'New view':'Edit view'),'',actions)+
      `<div class="query-panel editor">
        <div class="settings"><label>${t('View name')}<input id="name" maxlength="60" value="${esc(v.name)}"></label>
          ${select('base','Primary collection',Object.keys(data),v.base)}</div>
        ${tabs}
        ${joins ? v.joins.map(joinRow).join('') || `<p class="hint">${t('Add a collection to match records across sources.')}</p>` :
          `<div class="column-labels"><span>${t('Source field')}</span><span>${t('Column heading')}</span></div>${v.cols.map(columnRow).join('')}`}
        <div class="toolbar bottom">${joins?btn('addjoin','Add join','add','secondary outline',remaining(v).length?'':'disabled'):
          btn('addcol','Add column','add','secondary outline',v.cols.length===fields(v).length?'disabled':'')}
          ${id!=='new'?btn('removeview','Delete view','trash','plain danger'):''}</div>
      </div>
      <div id="results" aria-live="polite">${table(v,true)}</div>`;
  }
  function paint() {
    shell();
    main.innerHTML=`<div id="feedback" role="status">${t(message)}</div>
      <div id="collections-content">${draft?editor():id==='overview'?overview():browse()}</div>
      <footer class="workspace-footer">Razzie Cloud · ${t('Collections')}</footer>`;
    message='';
  }
  function route() {
    dialog.close();
    const [key,mode]=location.hash.slice(1).split('/');
    const previous=id, filtered=current;
    id=key||'orders';
    if(![...Object.keys(data),...Object.keys(views),'overview','new'].includes(id)) id='overview';
    if(id==='new'&&!Object.keys(data).length) id='overview';
    tab=mode==='columns'?'columns':'joins';
    search='';
    current=views[id]?structuredClone(views[id]):data[id]?baseView(id):null;
    draft=id==='new'?{...baseView(Object.keys(data)[0]),name:''}:views[id] && mode?structuredClone(current):null;
    if(draft && previous===id && filtered && views[id]) {
      draft.filter=filtered.filter;
      draft.sort=filtered.sort;
    }
    paint();
    window.scrollTo(0,0);
    if(data[id] && mode==='delete') removeSource();
  }
  function modal(title,body,actions='') {
    $('dialog article').innerHTML=`<div class="dialog-heading"><h2 id="modal-heading">${esc(title)}</h2>
      ${small('close',t('Close'),'close')}</div><div class="body">${body}
      ${actions?`<div class="toolbar">${actions}</div>`:''}</div>`;
    if(!dialog.open) dialog.showModal();
  }
  function removeSource() {
    const used=Object.entries(views).filter(([,v])=>sources(v).includes(id));
    if(!used.length) {
      modal(t('Delete collection')+' · '+id, t('Remove this sample collection and its records?'),
        btn('close','Cancel')+btn('confirmdelete','Delete collection','trash',''));
      return;
    }
    modal(t('Cannot delete collection'),`<p><strong>${id}</strong> · ${t('Used by these views')}</p>
      ${used.map(([k,v])=>`<a class="collection-card" href="#${k}/joins">${icon('eye')}
        <div><h2>${esc(v.name)}</h2><p>${t(v.base===id?'Primary collection':'Joined collection')}</p></div>${icon('edit')}</a>`).join('')}
      <p>${t('Edit or delete these views before deleting the collection.')}</p>`,btn('close','Close','',''));
  }
  function records(index) {
    const row=rows(current)[index];
    modal(t('Source records'),sources(current).map(name=>`<details ${name===current.base?'open':''}>
      <summary>${name}</summary>${row[keys(name)[0]]==null?t('No match'):keys(name).map(k=>
        `<div class="pair"><span>${field(k)}</span>${cell(row,k)}</div>`).join('')}</details>`).join(''));
  }
  function queryDialog(kind) {
    const filter=kind==='filter';
    const rule=current[kind];
    const k=rule?.key||current.cols[0].key;
    modal(t(filter?'Filter':'Sort'),select('key','Field',fields(current),k)+
      (filter?'<div id="values"></div>':select('direction','Direction',['Ascending','Descending'],rule?.desc?'Descending':'Ascending',t)),
      btn('clear:'+kind,'Clear')+btn('apply:'+kind,'Apply','check',''));
    if(filter) valueSelect(k,rule?.value);
  }
  function valueSelect(k,value) {
    $('#values').innerHTML=select('value','Equals',[...new Set(data[source(k)].map(r=>String(r[k])))],value);
  }
  function addDialog(join) {
    const choices=join?remaining(draft):fields(draft).filter(k=>!draft.cols.some(c=>c.key===k));
    modal(t(join?'Add join':'Add column'),select('choice',join?'Collection':'Source field',choices,choices[0]),
      btn('close','Cancel')+btn(join?'join':'column',join?'Add join':'Add column','add',''));
  }
  function exportRows(format) {
    const csv=v=>'"'+String(v??'').replaceAll('"','""')+'"';
    const result=rows(current);
    const cols=current.cols;
    const text=format==='csv'?[cols.map(c=>csv(/^[\s=+@-]/.test(c.name)?"'"+c.name:c.name)).join(','),...result.map(row=>cols.map(c=>csv(row[c.key])).join(','))].join('\r\n')
      :JSON.stringify(result.map(row=>Object.fromEntries(cols.map(c=>[c.name,row[c.key]??null]))),null,2);
    const link=document.createElement('a');
    link.download='collections-sample.'+format;
    link.href=URL.createObjectURL(new Blob([text],{type:format==='csv'?'text/csv':'application/json'}));
    link.click();
    setTimeout(()=>URL.revokeObjectURL(link.href),1000);
    dialog.close();
  }
  function move(i,j) {
    draft.cols.splice(j,0,draft.cols.splice(i,1)[0]);
    paint();
    const control=$('[data-index="'+j+'"] button:not(:disabled)');
    control?.focus({preventScroll:true});
  }
  function persist(fn) {
    if(location.protocol==='file:') return fn();
    if(pending) return;
    pending=fn;
    $('#apply').click();
  }
  $('#apply').addEventListener('htmx:afterRequest',e=>{
    const finish=pending;
    pending=null;
    if(e.detail.successful && $('#receipt [data-applied]')) finish?.();
    else $('#feedback').textContent=t('Could not load the sample. Try again.');
  });
  const val=name=>$('[data-change="'+name+'"]').value;
  function save() {
    const names=draft.cols.map(c=>c.name.trim()||field(c.key));
    if(!draft.name.trim() || new Set(names).size!==names.length) {
      $('#feedback').textContent=t('Enter a view name and give each column a different heading.');
      main.scrollIntoView();
      return;
    }
    const saved=structuredClone(draft);
    saved.cols.forEach((c,i)=>c.name=names[i]);
    const key=id==='new'?crypto.randomUUID():id;
    persist(()=>{
      views[key]=saved;
      message='View saved in this preview. Reload to reset.';
      location.hash=key;
    });
  }
  function tabTo(name) {
    tab=name;
    history.replaceState(null,'','#'+id+'/'+tab);
    paint();
    $('.tabs [aria-pressed="true"]').focus({preventScroll:true});
  }
  function action(raw) {
    const [act,arg]=raw.split(':');
    const i=Number(arg);
    switch(act) {
      case 'theme': root.dataset.theme=root.dataset.theme==='dark'?'light':'dark'; shell(); break;
      case 'language': root.lang=langs[(langs.indexOf(root.lang)+1)%langs.length]; paint(); break;
      case 'close': dialog.close(); break;
      case 'edit': location.hash=id+'/joins'; break;
      case 'new': location.hash='new'; break;
      case 'cancel': location.hash=id==='new'?'overview':id; break;
      case 'save': save(); break;
      case 'joins': case 'columns': tabTo(act); break;
      case 'delete': removeSource(); break;
      case 'confirmdelete': case 'confirmview': {
        const key=id;
        persist(()=>{
          delete (act==='confirmdelete'?data:views)[key];
          message='Removed from this preview. Reload to reset.';
          location.hash='overview';
        });
        break;
      }
      case 'removeview': modal(t('Delete view'),t('Remove this sample view? Source records will be kept.'),
        btn('close','Cancel')+btn('confirmview','Delete view','trash','')); break;
      case 'up': case 'down': move(i,i+(act==='up'?-1:1)); break;
      case 'remove': draft.cols.splice(i,1); paint(); break;
      case 'addjoin': case 'addcol': addDialog(act==='addjoin'); break;
      case 'column': {
        const k=val('choice');
        const name=draft.cols.some(c=>c.name===field(k))?k:field(k);
        draft.cols.push(column(k,name)); dialog.close(); paint(); break;
      }
      case 'join': {
        const target=val('choice');
        const left=fields(draft);
        const to=keys(target).find(k=>left.some(f=>field(k)===field(f)))||keys(target)[0];
        const from=left.find(k=>field(k)===field(to))||left.find(k=>types(k)===types(to));
        draft.joins.push({target,from,to,type:'Left join'});
        dialog.close(); paint(); break;
      }
      case 'unjoin': {
        const keep=[draft.base];
        draft.joins=draft.joins.filter((j,n)=>{
          if(n===i || !keep.includes(source(j.from))) return false;
          keep.push(j.target); return true;
        });
        draft.cols=draft.cols.filter(c=>keep.includes(source(c.key)));
        if(!draft.cols.length) draft.cols=baseView(draft.base).cols;
        for(const k of ['filter','sort']) if(draft[k]&&!keep.includes(source(draft[k].key))) draft[k]=null;
        paint(); break;
      }
      case 'reset': route(); break;
      case 'filter': case 'sort': queryDialog(act); break;
      case 'clear': case 'apply':
        current[arg]=act==='clear'?null:arg==='filter'?{key:val('key'),value:val('value')}:
          {key:val('key'),desc:val('direction')==='Descending'};
        dialog.close(); paint(); break;
      case 'export': modal(t('Export'),t('Download the visible columns in their current order.'),
        btn('download:csv','CSV','export')+btn('download:json','JSON','export','')); break;
      case 'download': exportRows(arg); break;
    }
  }
  document.addEventListener('click',e=>{
    const control=e.target.closest('[data-act]');
    const row=e.target.closest('[data-record]');
    if(control) action(control.dataset.act);
    else if(row) records(Number(row.dataset.record));
  });
  document.addEventListener('keydown',e=>{
    if(e.key==='Enter'&&e.target.matches('[data-record]')) e.target.click();
  });
  document.addEventListener('input',({target})=>{
    if(target.id==='search') { search=target.value; $('#results').innerHTML=table(current); }
    if(target.id==='name') draft.name=target.value;
    if(target.hasAttribute('data-alias')) {
      draft.cols[target.dataset.alias].name=target.value;
      $('#results').innerHTML=table(draft,true);
    }
  });
  document.addEventListener('change',({target})=>{
    if(!target.dataset.change) return;
    const [key,i]=target.dataset.change.split(':');
    if(key==='navigate') location.hash=target.value;
    if(key==='key' && $('#values')) valueSelect(target.value);
    if(key==='base') {
      draft={...baseView(target.value),name:draft.name}; paint();
    }
    if(i!=null) {
      const j=draft.joins[i];
      j[key]=target.value;
      if(types(j.from)!==types(j.to)) j.to=keys(j.target).find(k=>types(k)===types(j.from));
      paint();
      $('[data-change="'+target.dataset.change+'"]').focus({preventScroll:true});
    }
  });
  main.addEventListener('dragstart',e=>{
    if(!e.target.closest('.handle')) return;
    dragged=Number(e.target.closest('.column-row').dataset.index);
    e.dataTransfer.setData('text/plain',String(dragged));
  });
  main.addEventListener('dragover',e=>{
    const row=e.target.closest('.column-row');
    if(!row||dragged==null) return;
    e.preventDefault();
    $('.drop')?.classList.remove('drop');
    row.classList.add('drop');
  });
  main.addEventListener('drop',e=>{
    const row=e.target.closest('.column-row');
    if(!row||dragged==null) return;
    e.preventDefault(); move(dragged,Number(row.dataset.index)); dragged=null;
  });
  document.addEventListener('dragend',()=>{dragged=null; $('.drop')?.classList.remove('drop');});
  window.addEventListener('hashchange',route);
  route();
})();
