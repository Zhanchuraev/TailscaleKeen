'use strict';

Object.assign(enMessages,{
 'Публичная ссылка Funnel':'Public Funnel link',
 'Настройки Funnel изменились. Обновите список и повторите проверку.':'Funnel settings have changed. Refresh the list and review again.',
 'Результат не подтверждён. Проверьте публичные ссылки на роутере командой tailscale funnel status.':'The change could not be verified. Check public links on the router with tailscale funnel status.',
 'Порт недоступен для Funnel. Проверьте службы роутера и правила Serve.':'Port unavailable for Funnel. Check router services and Serve rules.',
 'Любой пользователь интернета получит доступ к этому приложению без входа в Tailscale.':'Anyone on the internet will be able to access this application without signing in to Tailscale.',
 'Проверьте порт приложения и подтвердите публикацию в интернете.':'Check the application port and confirm public access.',
 'Публичная ссылка перестанет работать. Приложение на роутере продолжит работу.':'The public link will stop working. The application on the router will keep running.',
 'Проверьте, что приложение слушает именно 127.0.0.1 и отвечает по HTTP. Публичная ссылка не создана.':'Check that the application is bound specifically to 127.0.0.1 and responds over HTTP. The public link was not created.'
});

const serviceFunnel={
 render(s){
  const t=serveText;
  const reasons={
   headscale:t('В этой сети Funnel недоступен. Для публичных ссылок нужен официальный Tailscale. В Headscale можно открыть приложение внутри сети на вкладке Serve.','Funnel requires the official Tailscale network. With Headscale, use Serve to share an application inside the network.'),
   offline:t('Проверьте подключение к Tailscale и разрешение входящих соединений.','Check your Tailscale connection and permission to receive incoming connections.'),
   https:t('Узел не подтвердил MagicDNS и сертификат HTTPS. Проверьте настройки DNS в консоли Tailscale.','The node did not confirm both MagicDNS and HTTPS certificates. Check DNS settings in the Tailscale console.'),
   permission:t('Для этого узла не подтверждено разрешение Funnel. Проверьте атрибут funnel и доступные порты в политике Tailscale.','Funnel permission was not confirmed for this node. Check the funnel attribute and permitted ports in your Tailscale policy.'),
   client:t('Не удалось проверить возможности клиента и конфигурацию Serve. Проверьте локальную службу Tailscale.','Could not verify the client capabilities and Serve configuration. Check the local Tailscale service.'),
   busy:t('Нет свободных портов для новой ссылки. Действующие правила сохранены.','No ports are available for another link. Existing rules are unchanged.')
  };
  const rows=s.rules.map((r,i)=>`<tr>
   <td><code>${E(r.address)}</code></td><td>127.0.0.1:${E(r.target_port)}</td>
   <td><div class="serve-tools"><button data-funnel="copy" data-id="${i}">${t('Копировать','Copy')}</button>
    <button data-funnel="remove" data-id="${i}">${t('Закрыть доступ','Revoke access')}</button></div></td>
   </tr>`).join('');
  return `<h2>${t('Публичные ссылки Funnel','Public Funnel links')}</h2>
   <p class="serve-hint">${t('Откройте веб-приложение на роутере по HTTPS для всех пользователей интернета. Устанавливать Tailscale посетителям не нужно.','Share a web application on this router with anyone on the internet over HTTPS. Visitors do not need Tailscale.')}</p>
   ${s.reason?`<p class="note" role="status">${E(reasons[s.reason]||reasons.client)}</p>`:''}
   <div class="actions">
    ${!s.reason&&s.ports.length?`<button class="primary" data-funnel="new"><span aria-hidden="true">＋</span> ${t('Создать ссылку','Create link')}</button>`:''}
    <button data-funnel="reload">${t('Обновить','Refresh')}</button>
    <a target="_blank" rel="noopener noreferrer" href="https://tailscale.com/docs/features/tailscale-funnel">${t('Как работает Funnel','How Funnel works')}</a>
   </div>
   <div id="serve-edit"></div>
   ${rows?`<div class="table-wrap"><table class="table serve-table"><thead><tr>
    <th>${t('Публичная ссылка','Public link')}</th><th>${t('Приложение HTTP','HTTP application')}</th>
    <th>${t('Управление','Actions')}</th></tr></thead><tbody>${rows}</tbody></table></div>`:''}
   ${s.foreign?`<p class="note">${t('Есть другие или изменённые правила Funnel. Управляйте ими через tailscale funnel.','Other or modified Funnel rules exist. Manage them with tailscale funnel.')}</p>`:''}`;
 },
 bind(root,s,reload,close){
  const t=serveText;
  for(const b of $$('[data-funnel]',root))b.onclick=()=>{
   const op=b.dataset.funnel,r=s.rules[Number(b.dataset.id)];
   if(op==='copy'){void copyAddress(r.address,b);return;}
   if(settingsEditors.get('serve')?.changed()&&!window.confirm(t('Сбросить изменения в правиле?','Discard changes to this rule?')))return;
   close();
   if(op==='reload'){void reload();return;}
   if(op==='remove'){void plan('service-funnel',{operation:'remove',port:r.port,revision:s.revision});return;}
   if(op==='new')this.edit(root,s,()=>{close();b.focus();});
  };
 },
 edit(root,s,close){
  const t=serveText;
  $('#serve-edit',root).innerHTML=`<form id="serve-form">
   <h3>${t('Новая публичная ссылка','New public link')}</h3>
   <div class="serve-fields">
    <label>${t('Публичный порт HTTPS','Public HTTPS port')}<select name="port">${s.ports.map(p=>`<option value="${E(p)}">${E(p)}</option>`).join('')}</select></label>
    <label>${t('Порт приложения на 127.0.0.1','Application port on 127.0.0.1')}<input type="number" inputmode="numeric" name="target_port" min="1024" max="65535" required autocomplete="off"></label>
   </div>
   <output class="serve-preview" aria-live="polite"></output>
   <p class="serve-hint">${t('Приложение должно слушать 127.0.0.1. Привязка ко всем адресам (0.0.0.0) не подходит.','Bind the application to 127.0.0.1. Listeners on all addresses (0.0.0.0) are unsupported.')}</p>
   <p class="note warn">${t('Все страницы приложения станут доступны из интернета без входа в Tailscale. Проверьте защиту самого приложения. Не публикуйте панели управления и служебные порты. Ссылка сохранится после перезагрузки.','Anyone on the internet can reach every page of the application without signing in to Tailscale. Check the application’s own access controls. Never publish admin interfaces or system services. The link persists across restarts.')}</p>
   <label class="check-row"><input type="checkbox" name="public" required autocomplete="off">${t('Разрешаю публичный доступ к этому приложению','I allow public access to this application')}</label>
   <div class="actions"><button type="submit" class="primary" disabled>${t('Проверить изменения','Review changes')}</button><button type="button" data-funnel="cancel">${t('Отмена','Cancel')}</button></div>
  </form>`;
  const form=$('#serve-form',root),f=form.elements;
  decorateFields(form);
  const params=()=>({operation:'publish',port:Number(f.port.value),target_port:Number(f.target_port.value),revision:s.revision,public:f.public.checked});
  const refresh=serveDraft(form,params,'service-funnel',p=>p.public&&p.target_port!==p.port&&f.target_port.validity.valid&&s.ports.includes(p.port));
  function preview(e){
   if(e&&e.target!==f.public)f.public.checked=false;
   const p=params();
   $('output',form).textContent='https://'+s.dns+(p.port===443?'':':'+p.port)+'/ → http://127.0.0.1:'+(p.target_port||'…');
   refresh(p);
  }
  form.oninput=form.onchange=preview;
  $('[data-funnel=cancel]',form).onclick=close;
  preview();
  f.target_port.focus();
 }
};
