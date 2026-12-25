'use strict';

// Credentials are only shown in a temporary dialog. The history response
// contains a boolean, never a secret or a reusable authentication header.
const panelMonitorExport=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const endpoint='/api/monitor/metrics';
 let dialog=null, generation=0, timer;
 function view(enabled){
  return `<section id="mon-export" aria-labelledby="mon-export-title">
   <h2 id="mon-export-title">Prometheus · Grafana</h2>
   <div class="mon-controls">
    <span role="status">${enabled?t('Токен активен','Token active'):t('Доступ по токену выключен','Token access off')}</span>
    <a href="${endpoint}" download="tailscalekeen.prom">${t('Скачать метрики','Download metrics')}</a>
    ${enabled?
     `<button type="button" data-export-op="rotate">${t('Заменить токен','Rotate token')}</button>
      <button type="button" class="quiet" data-export-op="revoke">${t('Отозвать токен','Revoke token')}</button>`:
     `<button type="button" data-export-op="create">${t('Создать токен','Create token')}</button>`}
   </div>
   <p class="mon-note">${t('Токен разрешает только чтение общей статистики. Имена и адреса устройств исключены.','The token only grants access to aggregate statistics. Device names and addresses are excluded.')}</p>
   ${location.protocol==='http:'?`<p class="mon-attention">${t('HTTP передаёт токен открытым текстом. Используйте HTTPS, Tailscale или доверенную локальную сеть.','HTTP sends the token in clear text. Use HTTPS, Tailscale or a trusted LAN.')}</p>`:''}
   <details><summary>${t('Как подключить Grafana','Connect Grafana')}</summary>
    <p>${t('Создайте токен и сохраните его в закрытом файле на сервере Prometheus. В scrape_configs добавьте блок ниже. Укажите адрес панели, доступный Prometheus.','Create a token and save it in a private file on the Prometheus server. Add this block to scrape_configs using a panel address reachable by Prometheus.')}</p>
    <pre>- job_name: tailscalekeen
  scrape_interval: 1m
  scheme: ${location.protocol==='https:'?'https':'http'}
  metrics_path: ${endpoint}
  authorization:
    type: Bearer
    credentials_file: /etc/prometheus/tailscalekeen.token
  static_configs:
    - targets: ['${E(location.host)}']</pre>
    <p>${t('В Grafana добавьте источник данных Prometheus. Для графика приёма выберите','In Grafana, add a Prometheus data source. To plot receive speed, select')} <code>tailscalekeen_receive_bytes_per_second</code>.</p>
   </details>
  </section>`;
 }
 function closeToken(){
  clearTimeout(timer);
  if(!dialog)return;
  $('input',dialog).value='';
  dialog.close();
  dialog.remove();
  dialog=null;
 }
 function showToken(token){
  closeToken();
  const d=document.createElement('dialog');
  dialog=d;
  d.setAttribute('aria-labelledby','mon-token-title');
  d.innerHTML=`<div class="dialog-head"><h2 id="mon-token-title">${t('Токен Prometheus','Prometheus token')}</h2>
   <button type="button" class="icon-button" data-token-close aria-label="${t('Закрыть','Close')}">×</button></div>
   <p>${t('Скопируйте токен сейчас. После закрытия окна или через две минуты он исчезнет.','Copy the token now. It disappears when you close this dialog or after two minutes.')}</p>
   <input type="text" aria-labelledby="mon-token-title" readonly spellcheck="false" autocomplete="off">
   <p role="status"></p><div class="dialog-actions">
   <button type="button" class="primary" data-token-copy>${t('Скопировать','Copy')}</button>
   <button type="button" data-token-close>${t('Закрыть','Close')}</button></div>`;
  const input=$('input',d);
  input.value=token;
  input.onclick=()=>input.select();
  $('[data-token-copy]',d).onclick=async()=>{
   if(dialog!==d)return;
   let copied=false;
   if(window.isSecureContext&&navigator.clipboard?.writeText){
    try{await navigator.clipboard.writeText(input.value);copied=true}catch{}
   }
   if(dialog!==d)return;
   if(!copied){
    input.focus();input.select();
    try{copied=document.execCommand('copy')}catch{}
   }
   $('[role=status]',d).textContent=copied?t('Токен скопирован','Token copied'):t('Скопируйте выделенный текст вручную.','Copy the selected text manually.');
  };
  for(const b of $$('[data-token-close]',d))b.onclick=closeToken;
  d.onclose=()=>{if(dialog===d)closeToken()};
  document.body.append(d);
  d.showModal();
  timer=setTimeout(closeToken,120000);
 }
 function mount(onChanged){
  const root=$('#mon-export');
  if(!root)return;
  const gen=++generation;
  const buttons=$$('[data-export-op]',root);
  for(const button of buttons)button.onclick=async()=>{
   if(button.disabled||gen!==generation)return;
   const action=button.dataset.exportOp;
   if(action==='rotate'&&!window.confirm(t('Заменить токен? Старый сразу перестанет работать.','Rotate token? The current token will immediately stop working.')))return;
   if(action==='revoke'&&!window.confirm(t('Отозвать токен и прекратить сбор метрик через него?','Revoke the token and stop scrapes using it?')))return;
   for(const b of buttons)b.disabled=true;
   try{
    const reply=await api('/api/monitor/token',{action});
    if(gen!==generation||!session.authenticated||!root.isConnected)return;
    onChanged?.(reply.token_enabled);
    root.outerHTML=view(reply.token_enabled);
    mount(onChanged);
    if(reply.token)showToken(reply.token);
    else toast(t('Токен отозван','Token revoked'));
   }catch(error){
    if(gen===generation&&root.isConnected){
     for(const b of buttons)b.disabled=false;
     toast(t(error.message,'Could not update the token. Use HTTPS or the local panel IP and refresh the page.'),true);
    }
   }
  };
 }
 function reset(){generation++;closeToken()}
 window.addEventListener('pagehide',closeToken);
 return {view,mount,reset};
})();
