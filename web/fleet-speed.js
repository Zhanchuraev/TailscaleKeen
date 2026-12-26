'use strict';

const fleetSpeed=(()=>{
 const t=serveText;
 const paths={direct:t('Напрямую','Direct'),relay:'Peer Relay',derp:'DERP',unknown:t('Нет данных','Unknown')};
 const duration=us=>Number.isSafeInteger(us)&&us>0&&us<=20000000;
 const speed=us=>(4*1024*1024*8/us).toLocaleString(panelLocale,{maximumFractionDigits:2})+' '+t('Мбит/с','Mbps');
 function result(v,realm,source){
  if(v?.realm!==realm||v.source!==source||v.bytes!==4194304||!duration(v.upload_us)||!duration(v.download_us)
    ||!Number.isSafeInteger(v.at)||v.at<=0||!Object.hasOwn(paths,v.before)||!Object.hasOwn(paths,v.after))throw Error();
  const stats=[[t('Отправка','Upload'),speed(v.upload_us)],[t('Получение','Download'),speed(v.download_us)],
   [t('Путь до замера','Path before'),paths[v.before]],[t('Путь после замера','Path after'),paths[v.after]]];
  return `<dl class="fleet-stats" data-speed-result>${stats.map(([k,x])=>`<div><dt>${k}</dt><dd>${E(x)}</dd></div>`).join('')}</dl>
   <p class="muted">${E(date(v.at))} · ${t('Путь мог меняться во время замера.','The path may have changed during the test.')}</p>`;
 }
 function mount(pane,{node,self,realm,supported,alive}){
  if(!supported){
   pane.innerHTML=`<p class="muted" data-speed-legacy>${t('Для замера скорости обновите обе панели до версии 1.49.0 или новее.','Update both panels to 1.49.0 or later to test speed.')}</p>`;
   return;
  }
  pane.innerHTML=`<section class="fleet-control">
   <h3>${t('Скорость между роутерами','Router-to-router speed')}</h3>
   <p>${E(self.name||self.ip)} ⇄ ${E(node.name||node.ip)}</p>
   <p class="muted">${t('Замер показывает скорость передачи по Tailscale между этими роутерами. На результат влияют задержка, загрузка роутеров и тип соединения. Скорость тарифа провайдера может отличаться.','This measures Tailscale throughput between these routers. Latency, router load and connection type affect the result. Your ISP speed may differ.')}</p>
   <div role="status" data-speed-status></div>
   <div class="actions"><button type="button" class="primary" data-speed-check>${t('Проверить скорость','Test speed')}</button></div>
   <div data-speed-confirm hidden>
    <p>${t('Роутеры передадут до 4 МиБ тестовых данных в каждую сторону. Замер займёт до 20 секунд и может ненадолго замедлить сеть. Запускать можно раз в минуту.','Routers will exchange up to 4 MiB of test data each way. The test takes up to 20 seconds and may briefly slow the network. One test per minute.')}</p>
    <div class="actions"><button type="button" class="primary" data-speed-start>${t('Начать замер','Start test')}</button>
    <button type="button" data-speed-back>${t('Отмена','Cancel')}</button></div>
   </div>
   <div hidden data-speed-active><button type="button" data-speed-stop>${t('Остановить','Stop')}</button></div>
  </section>`;
  const check=$('[data-speed-check]',pane),confirm=$('[data-speed-confirm]',pane),active=$('[data-speed-active]',pane);
  const output=$('[data-speed-status]',pane),start=$('[data-speed-start]',pane);
  let request=null,timer;
  function show(mode){
   check.hidden=mode!=='check';
   confirm.hidden=mode!=='confirm';
   active.hidden=mode!=='active';
  }
  function finish(msg){
   clearTimeout(timer);
   request=null;
   output.innerHTML=msg;
   show('check');
  }
  check.onclick=()=>{
   if(!alive()||request)return;
   show('confirm');
   start.focus();
  };
  $('[data-speed-back]',pane).onclick=()=>{show('check');check.focus()};
  $('[data-speed-stop]',pane).onclick=()=>{
   request?.abort();
   finish(t('Замер остановлен. Повторите через минуту.','Test stopped. Try again in a minute.'));
  };
  start.onclick=async()=>{
   if(!alive()||request||confirm.hidden)return;
   const ctrl=request=new AbortController();
   timer=setTimeout(()=>ctrl.abort(),26000);
   show('active');
   output.textContent=t('Идёт замер скорости…','Measuring speed…');
   try{
    const v=await api('/api/fleet-speed',{realm,source:node.id,confirm:true},ctrl.signal);
    if(alive()&&request===ctrl)finish(result(v,realm,node.id));
   }catch(e){
    if(!alive()||request!==ctrl)return;
    const errors={
     403:t('Проверьте право «Администратор роутера» на удалённом роутере.','Check Router administrator access on the remote router.'),
     409:t('Обновите данные роутеров и проверьте версии панелей.','Refresh router details and check both panel versions.'),
     429:t('Замер уже идёт или с прошлого запуска не прошла минута.','A test is running or less than a minute has passed since the last start.')
    };
    finish(errors[e.status]||t('Замер не завершён. Проверьте связь между роутерами и повторите через минуту.','Test incomplete. Check the connection between routers and try again in a minute.'));
   }
  };
  return ()=>{clearTimeout(timer);request?.abort();request=null};
 }
 return {mount};
})();
