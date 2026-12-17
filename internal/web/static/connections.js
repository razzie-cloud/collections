(() => {
  'use strict';
  // Fragments are erased before any request or history snapshot. Nothing is kept
  // in browser storage; refresh deliberately requires restarting in Watchtower.
  let handoff;
  if(location.pathname==='/connections/new') {
    const fragment=location.hash.slice(1);
    history.replaceState(history.state,'',location.pathname);
    if(fragment.length<=4096){
      const p=new URLSearchParams(fragment),keys=['client','state','challenge','monitor','version','name','trigger'];
      if([...p.keys()].length===keys.length&&keys.every(k=>p.getAll(k).length===1)){
        handoff=Object.fromEntries(p);handoff.version=Number(handoff.version);
      }
    }
  }
  window.initCollectionsConnections=(state,signal)=>{
    const content=document.querySelector('#collections-content'),feedback=document.querySelector('#feedback');
    const messages=JSON.parse(document.querySelector('#collections-state').dataset.messages),t=s=>messages[s]||s;
    document.querySelector('#heading-actions').replaceChildren();content.replaceChildren();
    document.querySelectorAll('.sidebar [aria-current]').forEach(n=>n.removeAttribute('aria-current'));
    document.querySelector('.sidebar a[href="/connections"]').setAttribute('aria-current','page');
    const el=(tag,text)=>{const n=document.createElement(tag);if(text!==undefined)n.textContent=text;return n;};
    const label=(text,input)=>{const n=el('label');if(input.type==='checkbox'){n.append(input,el('span',text));}else{n.append(document.createTextNode(text),input);}return n;};
    const choice=(items)=>{const n=el('select');for(const [v,s]of items)n.append(new Option(s,v));return n;};
    const button=(text,action)=>{const b=el('button',text);b.type='button';b.onclick=()=>run(async()=>{b.disabled=true;try{await action();}finally{b.disabled=false;}});return b;};
    const run=async fn=>{try{await fn();}catch(e){if(e.name!=='AbortError')feedback.textContent=e.message||t('Could not complete the connection. Start again in Watchtower.');}};
    async function request(path,data,method='POST'){
      const res=await fetch(path,{method,signal,redirect:'error',headers:{'Content-Type':'application/json','Accept':'application/json'},body:data===undefined?undefined:JSON.stringify(data),cache:'no-store'});
      const body=await res.json();if(!res.ok)throw Error(body.error||t('Could not complete the connection. Start again in Watchtower.'));return body;
    }
    const link=(text,path)=>{const a=el('a',text);a.href=path;return a;};
    const triggers={every:t('Every successful run'),changed:t('When the value changes'),matched:t('When the condition matches')};
    if(state.connection_screen==='list'){
      content.append(el('p',t('Connections may only append records. Revoking leaves saved records in place.')));
      for(const g of state.grants||[]){
        const box=el('article');box.className='connection-panel';box.append(el('h2',g.source.name),el('p',g.source.client+' · '+g.collection+' · '+triggers[g.source.trigger]));
        const statuses={inactive:t('Awaiting activation'),active:t('Connected'),paused:t('Paused'),stale:t('Mapping review required'),revoked:t('Revoked')};
        box.append(el('p',statuses[g.status]),el('p',t('Accepted records:')+' '+g.accepted_count),el('p',t('Last accepted:')+' '+(g.last_accepted_at?new Date(g.last_accepted_at).toISOString():t('Never'))));
        const actions=el('div');actions.className='toolbar';
        for(const [op,text]of [['pause',t('Pause')],['resume',t('Resume')],['revoke',t('Revoke')]]){
          if(op==='pause'&&g.status!=='active'||op==='resume'&&g.status!=='paused'||g.status==='revoked')continue;
          actions.append(button(text,async()=>{
            if(op==='revoke'&&!confirm(t('Revoke this connection? Saved records remain.')))return;
            await request('/connections/'+g.id+'/'+op,{revision:g.revision,confirm:op==='revoke'});location.reload();
          }));
        }
        if(['stale','paused','active'].includes(g.status))actions.append(link(t('Review mapping in Watchtower'),g.source_url));
        if(g.status==='stale')box.append(el('p',t('Reconnect from the saved monitor in Watchtower to review its mapping.')));
        box.append(actions);content.append(box);
      }
      if(!state.grants?.length)content.append(el('p',t('No connections yet. Start from a saved Watchtower monitor.')));
      return;
    }
    content.append(el('p',t('Approve append-only access for one saved monitor. No record reading, editing or deletion is permitted.')));
    if(!handoff){content.append(el('p',t('This handoff is missing or expired. Start again from the saved monitor in Watchtower.')),link(t('Cancel'),'/collections'));return;}
    run(async()=>{
      const h=handoff;handoff=undefined;
      const info=await request('/connections/inspect',h);
      content.append(el('p',t('Registered app:')+' '+info.registered_origin),el('h2',h.name),el('p',h.monitor+' · '+t('Version')+' '+h.version+' · '+triggers[h.trigger]));
      const form=el('form');form.noValidate=true;form.className='connection-approval';
      form.addEventListener('input',()=>{form.dataset.dirty='yes';document.dispatchEvent(new CustomEvent('collections:connection-dirty',{detail:true}));});
      form.addEventListener('change',()=>{form.dataset.dirty='yes';document.dispatchEvent(new CustomEvent('collections:connection-dirty',{detail:true}));});
      form.addEventListener('click',e=>{if(e.target.closest('a')&&form.dataset.dirty==='yes'&&!confirm(t('Discard unsaved changes?')))e.preventDefault();else if(e.target.closest('a'))document.dispatchEvent(new CustomEvent('collections:connection-dirty',{detail:false}));});
      const target=choice([['',t('Choose a collection')],...state.collections.map(c=>[c.id,c.name])]);
      form.append(label(t('Destination collection'),target));
      const fields=el('div');form.append(fields);let schema;
      target.onchange=()=>run(async()=>{
        fields.replaceChildren();schema=undefined;
        if(!target.value)return;
        const selected=target.value,c=await request('/collections/'+selected,undefined,'GET');if(target.value!==selected)return;schema=c;
        fields.append(el('p',t('Map at least one source value and every required field. Keys are literal top-level object keys.')));
        for(const f of c.fields){
          const box=el('fieldset');box.dataset.field=f.id;const legend=el('legend',f.label+(f.required?' *':''));box.append(legend);
          const kind=choice([['',t('Do not map')],['value',t('Whole selected value')],['key',t('Object key')],['observed_at',t('Observation time (UTC text)')],['date',t('Observation date (UTC)')],['constant',t('Typed constant (JSON)')]]);
          const argument=el('input');argument.maxLength=4096;argument.autocomplete='off';argument.spellcheck=false;
          const argLabel=label(t('Object key'),argument);argLabel.hidden=true;
          kind.onchange=()=>{argLabel.firstChild.textContent=kind.value==='constant'?t('Typed constant (JSON)'):t('Object key');argLabel.hidden=!['key','constant'].includes(kind.value);argument.value='';};
          box.append(label(t('Mapping source'),kind),argLabel,el('small',t('Field type:')+' '+({text:t('Text'),number:t('Number'),date:t('Date'),boolean:t('Boolean'),enum:t('Enumeration'),url:t('URL'),json:t('JSON')})[f.type]));
          if(f.choices?.length)box.append(el('pre',f.choices.map(c=>c.label+': '+JSON.stringify(c.id)).join('\n')));
          fields.append(box);
        }
      });
      let replace;
      if(info.previous){replace=el('input');replace.type='checkbox';form.append(label(t('Replace the existing connection and discard its queued deliveries?'),replace),el('p',info.previous.source.name+' · '+info.previous.collection));}
      const actions=el('div');actions.className='toolbar';const submit=el('button',t('Approve connection'));submit.type='submit';actions.append(submit,link(t('Cancel'),'/collections'));form.append(actions);
      form.onsubmit=e=>{e.preventDefault();run(async()=>{
        if(!schema||schema.id!==target.value||replace&&!replace.checked)throw Error(t('Choose a collection and confirm any replacement.'));
        const assignments=[];
        for(const box of fields.querySelectorAll('fieldset')){
          const source=box.querySelector('select').value;if(!source)continue;
          const a={field:box.dataset.field,source},value=box.querySelector('input').value;
          if(source==='key')a.key=value;
          // Preserve JSON numbers exactly: constants remain raw until encoding.
          if(source==='constant')a.raw=value;
          assignments.push(a);
        }
        let mapping;
        try{mapping='['+assignments.map(a=>{if(a.raw!==undefined){JSON.parse(a.raw);return JSON.stringify({field:a.field,source:a.source}).slice(0,-1)+',"value":'+a.raw+'}';}return JSON.stringify(a);}).join(',')+']';}catch{throw Error(t('Enter a valid JSON constant.'));}
        const payload={...h,collection_id:schema.id,schema_revision:schema.schema_revision,replace:!!replace?.checked,previous_id:info.previous?.id||'',previous_revision:info.previous?.revision||0};
        submit.disabled=true;
        try{
          const body=JSON.stringify(payload).slice(0,-1)+',"mapping":'+mapping+'}';
          const res=await fetch('/connections/approve',{method:'POST',signal,redirect:'error',headers:{'Content-Type':'application/json'},body});
          const data=await res.json();if(!res.ok)throw Error(data.error||t('Could not complete the connection. Start again in Watchtower.'));
          const destination=new URL(data.destination);if(destination.origin!==info.registered_origin||destination.pathname!=='/connections/collections/callback'||destination.search)throw Error(t('Could not complete the connection. Start again in Watchtower.'));
          document.dispatchEvent(new CustomEvent('collections:connection-dirty',{detail:false}));
          location.assign(destination.href);
        }finally{submit.disabled=false;}
      });};
      content.append(form);
    });
  };
})();
