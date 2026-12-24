'use strict';

Object.assign(enMessages,{
 'Проверьте домены и порты. Укажите до 64 уникальных доменов и разные порты прокси и приложения.':'Check domains and ports. Use up to 64 unique names and separate ports for the proxy and applications.',
 'Порт занят или зарезервирован. Выберите свободный порт от 1024 до 65535.':'Port busy or reserved. Choose a free port from 1024 to 65535.',
 'Профиль или правила доменов изменились. Обновите список.':'Profile or domain rules changed. Refresh the list.',
 'Не удалось прочитать правила доменов. Проверьте файл настроек текущего профиля.':'Could not read domain rules. Check the settings file for this profile.',
 'Не удалось сохранить правила доменов.':'Could not save domain rules.',
 'Не удалось запустить отдельный nginx из Entware. Выберите встроенный прокси или проверьте установку nginx.':'Could not start a separate Entware nginx instance. Select the built-in proxy or check the nginx installation.',
 'Прокси принимает HTTP только на 127.0.0.1. Проверьте существующие перенаправления на этот порт. DNS и правила Serve не изменятся.':'The proxy accepts HTTP only on 127.0.0.1. Check existing forwards to this port. DNS and Serve rules will stay unchanged.',
 'Настройки доменов не изменились.':'Domain settings are unchanged.'
});

const serviceDomains={
 render(s){
  const t=serveText;
  const control=(action,i,label)=>`<button type="button" class="icon-button" data-domain="${action}" data-id="${i}" title="${E(label)}" aria-label="${E(label)}">${icon(action==='edit'?'edit':'close')}</button>`;
  const rows=s.rules.map((r,i)=>`<tr>
   <td><strong>${E(r.domain)}</strong></td>
   <td>127.0.0.1:${E(r.target_port)}</td>
   <td><label class="check-row"><input type="checkbox" role="switch" data-domain="toggle" data-id="${i}" aria-label="${E(r.domain)}" ${r.enabled?'checked':''}>${lanServiceBadge(s.active&&r.enabled,r.enabled)}</label></td>
   <td><div class="serve-tools">${control('edit',i,t('Изменить','Edit')+' '+r.domain)}${control('remove',i,t('Удалить','Delete')+' '+r.domain)}</div></td>
  </tr>`).join('');
  return `<h2>${t('Домены и nginx','Domains and nginx')}</h2>
   <p class="serve-hint">${t('Один HTTP-порт для нескольких приложений роутера. Прокси выбирает приложение по точному имени сайта и отклоняет запросы к неизвестным доменам.','Use one HTTP port for several router applications. The proxy matches exact site names and rejects unknown domains.')}</p>
   <div class="actions">
    <button data-domain="new" class="primary" ${s.rules.length>=64?'disabled':''}><span aria-hidden="true">＋</span> ${t('Добавить домен','Add domain')}</button>
    <button data-domain="settings">${t('Настройки прокси','Proxy settings')}</button>
    <button data-domain="reload">${t('Обновить','Refresh')}</button>
   </div>
   <div class="serve-host">
    <strong>${s.engine==='nginx'?'nginx · Entware':t('Встроенный прокси','Built-in proxy')}</strong>
    <code>127.0.0.1:${E(s.port)}</code>
    ${lanServiceBadge(s.active,s.rules.some(r=>r.enabled))}
   </div>
   ${s.rules.some(r=>r.enabled)?`<p class="small muted">${t('Порт прокси и порты активных приложений нельзя использовать для панели. Проверьте другие перенаправления на эти порты.','The proxy port and enabled application ports are reserved against panel port changes. Check other forwards to these ports.')}</p>`:''}
   ${!s.ready?`<p class="note">${t('Для запуска подключите Tailscale и разрешите входящие соединения.','Connect Tailscale and allow incoming connections to start the proxy.')}</p>`:
   !s.active&&s.rules.some(r=>r.enabled)?`<p class="note">${t('Прокси не запущен. Проверьте порт и выбранный режим.','The proxy is inactive. Check the port and selected engine.')}</p>`:''}
   <div id="serve-edit"></div>
   <div class="table-wrap"><table class="table serve-table"><thead><tr>
    <th>${t('Домен','Domain')}</th><th>${t('Приложение HTTP','HTTP application')}</th><th>${t('Состояние','Status')}</th><th aria-label="${t('Действия','Actions')}"></th>
    </tr></thead><tbody>${rows||`<tr><td class="serve-empty" colspan="4">${t('Домены не настроены','No domains configured')}</td></tr>`}</tbody></table></div>
   <h3>${t('Как открыть сайт через Tailscale','Open a site over Tailscale')}</h3>
   <ol class="serve-hint">
    <li>${t('В своём DNS укажите для каждого домена A-запись с адресом роутера в Tailscale','In your DNS settings, point each domain’s A record to the router’s Tailscale address')} <strong>${E(s.ip||'—')}</strong>.</li>
    <li>${t('На вкладке «Роутер» создайте одно правило Serve с протоколом TCP. Выберите свободный входной порт, например 80, и локальный адрес','In the Router tab, create one TCP Serve rule. Choose an available listening port, such as 80, and set the local target to')} <code>127.0.0.1:${E(s.port)}</code>.</li>
    <li>${t('Проверьте права доступа в сети и вход в приложение. С разрешённого устройства откройте','Check network permissions and application sign-in. From an allowed device open')} <code>${E('http://'+(s.rules.find(r=>r.enabled)?.domain||'app.example.test'))}</code>. ${t('Для другого входного порта добавьте его к адресу.','Include the listening port in the URL if you chose a port other than 80.')}</li>
   </ol>
   <p class="small muted">${t('DNS и Serve настраиваются отдельно. Прокси не выпускает сертификаты и не поддерживает HTTPS и WebSocket. Каждый, у кого есть доступ к порту, может указать любое из настроенных имён.','Configure DNS and Serve separately. The proxy does not issue certificates or support HTTPS or WebSocket. Anyone with access to this port can request any configured name.')}</p>`;
 },

 bind(root,s,reload,close){
  const t=serveText;
  const params=rules=>({revision:s.revision,engine:s.engine,port:s.port,rules});
  for(const b of $$('[data-domain]',root))b.onclick=e=>{
   const op=b.dataset.domain,i=Number(b.dataset.id);
   if(op==='toggle')e.preventDefault();
   if(settingsEditors.get('serve')?.changed()&&!window.confirm(t('Сбросить изменения в правиле?','Discard changes to this rule?')))return;
   close();
   if(op==='reload'){void reload();return;}
   if(op==='remove'){void plan('service-domains',params(s.rules.filter((_,n)=>n!==i)));return;}
   if(op==='toggle'){void plan('service-domains',params(s.rules.map((r,n)=>n===i?{...r,enabled:!r.enabled}:r)));return;}
   this.edit(root,s,op==='new'?s.rules.length:i,op==='settings',()=>{close();b.focus();});
  };
 },

 edit(root,s,i,settings,close){
  const t=serveText,rule=s.rules[i];
  const port=(name,label,value)=>`<label>${label}<input type="number" inputmode="numeric" name="${name}" min="1024" max="65535" required value="${E(value)}"></label>`;
  const title=settings?t('Настройки прокси','Proxy settings'):rule?t('Изменение домена','Edit domain'):t('Новый домен','New domain');
  $('#serve-edit',root).innerHTML=`<form id="serve-form">
   <h3>${title}</h3>
   <div class="serve-fields">
    ${settings?'':`<label class="serve-target">${t('Домен','Domain')}<input name="domain" maxlength="253" required spellcheck="false" autocapitalize="off" autocomplete="off" placeholder="app.example.test" value="${E(rule?.domain||'')}"></label>
    ${port('target_port',t('Порт приложения','Application port'),rule?.target_port||8080)}`}
    ${settings||!s.rules.length?`<label>${t('Прокси','Proxy engine')}<select name="engine"><option value="builtin">${t('Встроенный','Built-in')}</option>
     <option value="nginx" ${s.engine==='nginx'?'selected':''} ${s.nginx?'':'disabled'}>nginx · Entware</option></select></label>
     ${port('port',t('Порт прокси','Proxy port'),s.port)}`:''}
   </div>
   ${settings||!s.rules.length?`${s.free_port&&s.free_port!==s.port?`<button type="button" class="text-link" data-domain="suggest">${t('Выбрать свободный порт','Use available port')} ${E(s.free_port)}</button>`:''}
    <p class="small muted">${s.nginx?t('При выборе nginx панель проверит конфигурацию и запустит отдельный экземпляр.','When you select nginx the panel tests its configuration and starts a separate instance.'):t('nginx из Entware не найден. Встроенный прокси работает без установки пакетов.','Entware nginx was not found. The built-in proxy requires no packages.')}</p>
    <p class="small muted">${t('Порт прокси общий для всех доменов этого профиля. Изменение порта потребует обновить перенаправление Serve.','The proxy port applies to all domains in this profile. Update your Serve forward if you change it.')}</p>`:''}
   ${settings?'':`<label class="check-row"><input type="checkbox" name="enabled" ${rule?.enabled?'checked':''}><span>${t('Включить правило','Enable rule')}</span></label>`}
   <div class="serve-preview"><output></output></div>
   <div class="actions"><button class="primary" type="submit">${t('Проверить изменения','Review changes')}</button><button type="button" data-domain="cancel">${t('Отмена','Cancel')}</button></div>
  </form>`;
  const form=$('#serve-form',root),f=form.elements;
  decorateFields(form);
  const params=()=>{
   const rules=[...s.rules];
   if(!settings)rules[i]={domain:f.domain.value.trim().toLowerCase().replace(/\.$/,''),target_port:Number(f.target_port.value),enabled:f.enabled.checked};
   return {revision:s.revision,engine:f.engine?.value||s.engine,port:f.port?Number(f.port.value):s.port,rules};
  };
  serveDraft(form,params,'service-domains');
  function preview(){
   const p=params(),r=p.rules[i];
   const reserved=v=>[1900,5252,5353,8092,41641,42587,42588,42589,Number(data.config?.port)].includes(v);
   const conflict=t('Порт зарезервирован или совпадает с портом приложения.','This port is reserved or conflicts with an application port.');
   f.port?.setCustomValidity(reserved(p.port)||p.rules.some(x=>x.target_port===p.port)?conflict:'');
   let text='127.0.0.1:'+(p.port||'…');
   if(!settings){
    const valid=/\.[a-z0-9-]*[a-z][a-z0-9-]*$/.test(r.domain)&&r.domain.split('.').every(part=>/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(part));
    const duplicate=s.rules.some((x,n)=>n!==i&&x.domain===r.domain);
    f.domain.setCustomValidity(!valid?t('Введите домен латиницей без протокола, порта и пути.','Enter an ASCII domain without a scheme, port or path.'):duplicate?t('Домен уже добавлен.','Domain already added.'):'');
    f.target_port.setCustomValidity(r.target_port===p.port||reserved(r.target_port)?conflict:'');
    text='http://'+(r.domain||'…')+' → '+text+' → 127.0.0.1:'+(r.target_port||'…');
   }
   $('output',form).textContent=text;
  }
  form.oninput=preview;
  const suggest=$('[data-domain=suggest]',form);
  if(suggest)suggest.onclick=()=>{f.port.value=s.free_port;preview();f.port.focus();};
  $('[data-domain=cancel]',form).onclick=close;
  preview();
  (settings?f.engine:f.domain).focus();
 }
};
