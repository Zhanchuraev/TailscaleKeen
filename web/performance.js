'use strict';

// Values in the report are fixed point. Gaps remain gaps, including the first
// CPU interval after a restart. No interpolation across missing samples.
const panelPerformance=(()=>{
 const t=(ru,en)=>panelLanguage==='en'?en:ru;
 const num=n=>n.toLocaleString(panelLocale,{maximumFractionDigits:1});
 const fields=()=>[
  ['CPU',t('Процессор','CPU'),100,'%'],
  ['RAM',t('Память','Memory'),100,'%'],
  ['Temp',t('Температура','Temperature'),10,' °C'],
  ['ClientCPU',t('Процессор · Tailscale','CPU · Tailscale'),100,'%'],
  ['ClientRSS',t('Память · Tailscale','Memory · Tailscale'),1024,t(' МиБ',' MiB')]
 ];
 function value(metrics,[key,,scale]){
  const n=metrics?.[key];
  return Number.isFinite(n)&&(key==='Temp'?n>=-400:n>=0)?n/scale:null;
 }
 const fmt=(n,unit)=>Number.isFinite(n)?num(n)+unit:'—';
 function plot(series,step,left,right,lo,hi,title,field){
  let d='',prev=null;
  for(const p of series){
   const stamp=field?p.at:p[0],n=field?value(p.resources,field):p[1];
   if(!Number.isFinite(n)){prev=null;continue}
   const x=Math.max(0,Math.min(300,300*(stamp-left)/(right-left)));
   const y=55-50*(n-lo)/(hi-lo);
   const adjacent=prev!=null&&stamp-prev<=step*1.5;
   d+=(adjacent?'L':'M')+x.toFixed(2)+' '+y.toFixed(2)+(adjacent?'':'h0');
   prev=stamp;
  }
  if(!d)return '';
  return `<svg class="perf-plot" role="img" aria-label="${E(title)}" viewBox="0 0 300 60" preserveAspectRatio="none">
   <path class="traffic-grid" d="M0 5H300 M0 30H300 M0 55H300"/><path class="traffic-line traffic-rx" d="${d}"/></svg>`;
 }
 const historyStart=data=>data.server_time-({hour:3600,day:86400,week:604800}[data.period]);
 function graph(data,field){
  const [key,name,,unit]=field,points=data.points||[];
  let min=Infinity,max=-Infinity;
  for(const p of points){
   const n=value(p.resources,field);
   if(n==null)continue;
   min=Math.min(n,min);max=Math.max(n,max);
  }
  const title=`<figcaption>${name} <b>—</b></figcaption>`;
  if(min===Infinity)return `<figure>${title}<span>${t('Пока нет замеров','No samples yet')}</span></figure>`;
  const end=data.server_time,start=historyStart(data);
  const lo=key==='Temp'?Math.floor(min/5)*5:0,hi=unit==='%'?100:Math.max(lo+5,Math.ceil(max/5)*5);
  const legend=t('Мин. ','Min ')+fmt(min,unit)+t(' · макс. ',' · max ')+fmt(max,unit);
  return `<figure>${title}${plot(points,data.step,start,end,lo,hi,name+' · '+legend,field)}<time></time><span>${legend}</span></figure>`;
 }
 function inspectResources(root,data){
  const points=data.points||[],start=historyStart(data),span=data.server_time-start;
  const metrics=fields(),charts=[];
  const readingFormat=new Intl.NumberFormat(panelLocale,{maximumFractionDigits:2});
  root.querySelectorAll('.perf-charts figure').forEach((figure,n)=>{
   const svg=figure.querySelector('svg');
   if(!svg)return;
   const field=metrics[n],cursor=document.createElementNS(svg.namespaceURI,'path');
   cursor.setAttribute('class','perf-cursor');
   svg.append(cursor);
   svg.setAttribute('role','slider');
   svg.setAttribute('tabindex','0');
   svg.setAttribute('aria-valuemin','1');
   svg.setAttribute('aria-valuemax',points.length);
   charts.push({svg,field,cursor,reading:figure.querySelector('b'),time:figure.querySelector('time')});
   svg.onpointermove=svg.onpointerdown=e=>{
    const box=svg.getBoundingClientRect();
    const at=start+span*(e.clientX-box.left)/box.width;
    show(nearestHistoryPoint(points,at));
   };
   svg.onkeydown=e=>{
    const next=chartKeyIndex(e,index,points.length);
    if(next!==null)show(next);
   };
  });
  let index;
  function show(i){
   if(i===index)return;
   index=i;
   const p=points[i],x=Math.max(0,Math.min(300,300*(p.at-start)/span));
   const stamp=chartPeriodLabel(p.at,data.step,data.server_time);
   for(const {svg,field,cursor,reading,time} of charts){
    const v=value(p.resources,field);
    const text=v==null?'—':readingFormat.format(v)+field[3];
    reading.textContent=text;
    time.textContent=stamp;
    cursor.setAttribute('d','M'+x.toFixed(2)+' 2V58');
    svg.setAttribute('aria-valuenow',i+1);
    svg.setAttribute('aria-valuetext',stamp+', '+(v==null?t('Нет замера','No sample'):text));
   }
  }
  if(charts.length)show(points.length-1);
 }
 function indicators(metrics,loss){
  const flags=[];
  if(metrics?.CPU>=9000)flags.push(t('Высокая загрузка процессора','High CPU usage'));
  if(metrics?.CPU>=9000&&metrics?.ClientCPU>=5000)flags.push(t('Клиент Tailscale занимает не менее половины мощности ЦП','Tailscale uses at least half the total CPU capacity'));
  if(metrics?.RAM>=9000)flags.push(t('Мало свободной памяти','Low available memory'));
  if(loss>0)flags.push(t('Есть пробы без ответа','Some probes unanswered'));
  return flags;
 }
 function observation(data){
  const samples=data.points||[],end=samples.at(-1);
  if(!end||data.server_time-end.at>2*data.step)return '';
  const trend=indicators(end.resources,end.loss);
  const traffic=p=>Number.isFinite(p?.rx)&&Number.isFinite(p.tx)?p.rx+p.tx:null;
  const now=traffic(end),prev=samples.at(-2);
  if(now!=null&&traffic(prev)>0&&end.at-prev.at<=data.step*1.5&&now<traffic(prev)/2){
   trend.unshift(t('Трафик за последний интервал снизился более чем вдвое. Возможно, устройства просто передавали меньше данных','Traffic more than halved in the latest interval. Demand may simply have dropped'));
  }
  if(!trend.length)return '';
  return `<p class="mon-note mon-attention" data-perf-note>${trend.join(' · ')}. ${t('Сравните с задержкой и типом соединения в то же время.','Check latency and connection type at the same time.')}</p>`;
 }
 function memoryStatus(report){
  if(!report)return '';
  const load={cpu:t('CPU роутера','router CPU'),client_cpu:t('CPU клиента','client CPU'),peers:t('число устройств в сети','online devices'),routes:t('число маршрутов','route count'),traffic:t('скорость трафика','traffic rate')};
  let result='';
  if(report.state==='compared'){
   result=report.processes.map(p=>{
    const trend=p.medians.map(v=>(v/1024).toLocaleString(panelLanguage,{maximumFractionDigits:2})).join(' → ');
    const text=p.suspect?t('Устойчивый рост. Проверьте процесс и его журнал.','Sustained growth. Check the process and its log.'):t('Порог роста не достигнут.','Below the growth threshold.');
    return `<p class="mon-note ${p.suspect?'mon-attention':''}"><b>${p.process==='panel'?'TailscaleKeen':'tailscaled'}</b> · ${trend} ${t('МиБ','MiB')} · ${text}</p>`;
   }).join('');
  }else{
   const text=report.state==='collecting'?t('Накапливаем данные. Замеров','Collecting data. Samples')+' · '+Number(report.samples):
    report.state==='load'?t('Нагрузка различается. Изменился показатель','Load differs. Changed metric')+' · '+E(load[report.field]||'—'):
    t('Недостаточно свежих замеров CPU, памяти, маршрутов или трафика.','Fresh CPU, memory, route or traffic data is missing.');
   result='<p class="mon-note">'+text+'</p>';
  }
  return `<section data-memory-watch><h3>${t('Рост памяти процессов','Process memory growth')}</h3>${result}
   <p class="mon-note">${t('Часовые медианы RSS за последние 4 часа при сходной нагрузке. Нужно от 45 замеров в каждом часе. Рост на 8 МиБ и 20 % за окно при увеличении на каждом шаге может указывать на утечку. Это также бывает при заполнении кеша.','Hourly median RSS over the last 4 hours at similar load. Each hour needs 45 or more samples. Steady growth of at least 8 MiB and 20% can indicate a leak. Cache growth can look similar.')}
   ${report.at?' · '+date(report.at):''}</p></section>`;
 }
 function history(root,data,reload){
  if(!root)return;
  const a=data.archive,available=!!(a&&a.revision&&data.epoch),saved=a?.enabled;
  const account=session;
  const title=t('Сохранять историю на накопителе','Save history to storage');
  const focused=root.querySelector('#mon-archive')===document.activeElement;
  root._report=data;
  root.innerHTML=`<h3>${t('Ресурсы роутера','Router resources')}</h3>
   <div class="perf-charts">${fields().map(f=>graph(data,f)).join('')}</div>
   <p class="mon-note">${date(historyStart(data))} — ${date(data.server_time)} · ${t('Средние за интервал. Загрузка Tailscale указана от мощности всех ядер.','Interval averages. Tailscale CPU is relative to all cores.')}</p>${observation(data)}
   ${memoryStatus(data.memory_watch)}
   ${available?`<label class="perf-save"><input type="checkbox" role="switch" id="mon-archive" ${saved?'checked':''}>${title}</label>`:''}
   ${available&&saved&&typeof a.devices==='boolean'?`<label class="perf-save"><input type="checkbox" role="switch" id="mon-device-archive" ${a.devices?'checked':''}>${t('Сохранять суточный трафик устройств за 30 дней','Keep daily device traffic for 30 days')}</label>`:''}
   ${available&&saved&&typeof a.lists==='boolean'?`<label class="perf-save"><input type="checkbox" role="switch" id="mon-list-archive" ${a.lists?'checked':''}>${t('Сохранять почасовой трафик списков за 30 дней','Keep hourly list traffic for 30 days')}</label>`:''}
   ${available&&saved&&typeof a.events==='boolean'?`<label class="perf-save"><input type="checkbox" role="switch" id="mon-event-archive" ${a.events?'checked':''}>${t('Сохранять обрывы и историю видимости за 30 дней','Keep disconnects and device visibility for 30 days')}</label>`:''}
   ${saved&&a.events?`<p class="mon-note">${t('Изменения видимости смотрите в «Событиях», причины обрывов в «Диагностике». Восстановлено событий','See Events for device visibility and Diagnostics for disconnects. Restored events')} · ${Number(a.restored_events||0)}</p>`:''}
   ${available&&saved&&typeof a.paths==='boolean'?`<label class="perf-save"><input type="checkbox" role="switch" id="mon-path-archive" ${a.paths?'checked':''}>${t('Сохранять журнал карты за сутки после перезагрузки','Keep 24 hours of map history across restarts')}</label>`:''}
   ${saved&&a.paths?`<p class="mon-note">${t('Восстановлено записей на карте','Restored map events')} · ${Number(a.restored_paths||0)}</p>`:''}
   <p class="mon-note">${t('Панель собирает замеры каждую минуту, даже если браузер закрыт. История за семь дней хранится в памяти до перезапуска панели, если сохранение выключено.','The panel samples every minute, even with your browser closed. Unsaved history lasts up to seven days or until the panel restarts.')}
   ${saved?t('Последняя запись','Last saved')+' · '+date(a.saved)+' · '+t('Восстановлено','Restored')+' '+Number(a.restored||0):''}</p>
   ${a?.error?`<p role="alert" class="mon-attention">${t('Ошибка архива. Проверьте накопитель Entware.','Archive error. Check the Entware drive.')}</p>`:''}
   ${a?.skipped?`<p class="mon-attention">${t('Пропущено повреждённых блоков','Damaged blocks skipped')} · ${Number(a.skipped)}</p>`:''}`;
  inspectResources(root,data);
  if(!available)return;
  const toggle=root.querySelector('#mon-archive');
  if(focused)toggle.focus({preventScroll:true});
  const current=()=>root.isConnected&&root._report===data&&session===account&&session.authenticated&&toggle.isConnected;
  const devices=root.querySelector('#mon-device-archive');
  const lists=root.querySelector('#mon-list-archive');
  const events=root.querySelector('#mon-event-archive');
  const paths=root.querySelector('#mon-path-archive');
  const changed=async event=>{
   const detail=event.target===devices;
   const listDetail=event.target===lists,saveLists=!!lists?.checked;
   const eventDetail=event.target===events,saveEvents=!!events?.checked;
   const pathDetail=event.target===paths,savePaths=!!paths?.checked;
   const enabled=toggle.checked,saveDevices=!!devices?.checked;
   toggle.checked=!!saved;
   if(devices)devices.checked=!!a.devices;
   if(lists)lists.checked=!!a.lists;
   if(events)events.checked=!!a.events;
   if(paths)paths.checked=!!a.paths;
   const pathQuestion=savePaths?t('Хранить на накопителе Entware до 256 смен пути и потерь связи с узлами и до 128 отключений роутера за сутки? Сохраняются время, коды устройств и типы связи без имён и IP-адресов.','Keep up to 256 peer path changes and disconnects plus 128 local disconnects for 24 hours on Entware? Times, device codes and connection types are saved without names or IP addresses.'):t('Удалить журнал карты с накопителя? Текущие записи останутся в памяти.','Delete saved map history? Current events will remain in memory.');
   const question=eventDetail?(saveEvents?t('Сохранять на накопителе Entware до 2048 изменений видимости и 128 обрывов за 30 дней? В архиве будут время, коды устройств и признаки сбоя без имён и IP-адресов.','Keep up to 2,048 visibility changes and 128 disconnects over 30 days on Entware storage? The archive includes times, device codes and failure signals without names or IP addresses.'):t('Удалить архив обрывов и видимости с накопителя? В памяти останутся до 512 событий за неделю и 32 обрыва.','Delete saved disconnects and visibility changes from storage? Up to 512 events over the last week and 32 disconnects will remain in memory.')):
    listDetail?(saveLists?t('Сохранять почасовые итоги списков за 30 дней на накопителе Entware? В архив попадают только идентификаторы списков и статистика.','Save 30 days of hourly list totals to Entware storage? Only list identifiers and statistics are stored.'):t('Удалить историю списков с накопителя? Итоги в памяти останутся.','Delete archived list statistics? In-memory totals remain.')):
    detail?(saveDevices?t('Сохранять суточные итоги за 30 дней на накопителе Entware? Имена и адреса заменяются идентификаторами.','Save 30 days of daily totals on Entware storage? Identifiers replace names and addresses.'):t('Удалить суточные итоги устройств с накопителя? Общая история сети останется.','Delete daily device totals from storage? General network history is preserved.')):
    enabled?t('Записывать замеры этой сети на накопитель Entware каждые 15 минут и при штатной остановке панели? Имена и адреса устройств в архив не входят.','Save samples for this network to Entware storage every 15 minutes and on clean shutdown? The archive excludes device names and addresses.'):
    t('Удалить сохранённые замеры этой сети с накопителя? Текущие графики останутся в памяти.','Delete saved samples for this network from storage? Current graphs remain in memory.');
   if(!current()||!window.confirm(pathDetail?pathQuestion:question))return;
   toggle.disabled=true;
   if(devices)devices.disabled=true;
   if(lists)lists.disabled=true;
   if(events)events.disabled=true;
   if(paths)paths.disabled=true;
   try{
    const reply=await api('/api/monitor/archive',{enabled,confirm:true,revision:a.revision,epoch:data.epoch,...(detail?{devices:saveDevices}:{}),...(listDetail?{lists:saveLists}:{}),...(eventDetail?{events:saveEvents}:{}),...(pathDetail?{paths:savePaths}:{})});
    if(current()&&reply?.enabled===enabled)toggle.checked=enabled;
   }catch(e){if(current())toast(e.message,true)}
   finally{if(current()){toggle.disabled=false;if(devices)devices.disabled=false;if(lists)lists.disabled=false;if(events)events.disabled=false;if(paths)paths.disabled=false;reload()}}
  };
  toggle.onchange=changed;
  if(devices)devices.onchange=changed;
  if(lists)lists.onchange=changed;
  if(events)events.onchange=changed;
  if(paths)paths.onchange=changed;
 }
 function fleet(root,routers,actions=()=>''){
  const f=fields(),health=t('В сети','Online'),rtt=t('Задержка','Latency'),lossText=t('Без ответа','Unanswered');
  const headers=[t('Роутер','Router'),health,rtt,lossText,t('ЦП','CPU'),t('Память','RAM'),t('Температура','Temperature'),'Tailscale'];
  const item=(col,content)=>`<td data-label="${headers[col]}">${content}</td>`;
  const series=routers.map(r=>r.performance?.slots).map(slots=>Array.isArray(slots)&&slots.length===12&&slots.some(s=>s.samples)?slots:null);
  const latency=s=>s.answers>0&&Number.isFinite(s.rtt)?s.rtt:null;
  const peak=Math.max(0,...series.flatMap(slots=>slots?.map(latency)||[]));
  const scale=Math.max(1,Math.ceil(peak));
  const reports=[],traces=[];
  const samples=series.flatMap(list=>list?.map(s=>value(s.metrics,f[2]))||[]).filter(Number.isFinite);
  const low=Math.min(0,...samples),high=Math.max(100,...samples);
  const rows=routers.map((r,index)=>{
   const slots=series[index],links=actions(index);
   if(!slots){
    reports.push([r.name,r.ready?t('Нет данных','No data'):r.status]);
    const name=`<th scope="row">${E(r.name)}${links}</th>`;
    return `<tr>${name}<td colspan="7">${E(!r.ready?r.status:t('Нет замеров за час. Нужна панель 1.49 или новее.','No hourly data. Requires panel 1.49 or later.'))}</td></tr>`;
   }
   const sum=k=>slots.reduce((a,x)=>a+x[k],0);
   const attempts=sum('attempts'),answers=sum('answers'),loss=attempts?100*(attempts-answers)/attempts:null;
   const online=100*sum('up')/sum('samples');
   const ms=answers?slots.reduce((a,x)=>a+x.answers*(x.rtt||0),0)/answers:null;
   const metrics=slots.at(-1).metrics;
   const warn=indicators(metrics,loss);
   if(online<100)warn.push(t('Были отключения','Disconnects observed'));
   const values=slots.map((s,i)=>[i,value(s.metrics,f[2])]);
   const temps=values.map(pair=>pair[1]).filter(Number.isFinite);
   const max=temps.length?Math.max(...temps):null;
   if(max>=85)warn.push(t('Высокая температура. Проверьте охлаждение','High temperature. Check cooling'));
   if(ms>=150)warn.push(t('Высокая задержка. Сравните Direct и DERP','High latency. Compare Direct and DERP'));
   if(attempts>=3&&loss>10)warn.push(t('Проверьте потери до узла и MTU пути','Check peer packet loss and path MTU'));
   const readings=f.map(field=>fmt(value(metrics,field),field[3]));
   reports.push([r.name,date(r.performance.at),health+' '+fmt(online,'%'),rtt+' '+fmt(ms,' ms'),lossText+' '+fmt(loss,'%'),...readings.map((n,i)=>f[i][1]+' '+n),t('Пик температуры','Peak temperature')+' '+fmt(max,' °C'),...warn]);
   if(temps.length)traces.push('<div class="fleet-trace"><strong>'+E(r.name)+'</strong><span>'+t('Пик','Peak')+' '+fmt(max,' °C')+'</span>'+plot(values,1,0,11,low,high,r.name+' · '+headers[6]+' · '+fmt(max,' °C'))+'</div>');
   const graph=(getter,n,unit,limit,title)=>{
    const values=slots.map((s,i)=>[i,getter(s)]);
    return fmt(n,unit)+plot(values,1,0,11,0,limit,r.name+' · '+title+' · '+fmt(n,unit));
   };
   const show=i=>fmt(value(metrics,f[i]),f[i][3]);
   return `<tr><th scope="row">${E(r.name)}<small>${date(r.performance.at)} · ${t('Замеров','Samples')} ${sum('samples')}</small>
    ${warn.length?`<small class="mon-attention">${warn.join(' · ')}</small>`:''}${links}</th>
    ${item(1,graph(s=>s.samples?100*s.up/s.samples:null,online,'%',100,health))}
    ${item(2,graph(latency,ms,t(' мс',' ms'),scale,rtt))}
    ${item(3,fmt(loss,'%')+`<small>${attempts-answers} / ${attempts}</small>`)}
    ${item(4,show(0))}${item(5,show(1))}${item(6,show(2))}${item(7,show(3)+`<small>${show(4)}</small>`)}</tr>`;
  });
  root.innerHTML=`<h2>${t('Последний час','Last hour')}</h2>
   <p class="mon-note">${t('Графики по пять минут. «В сети» — доля успешных замеров состояния Tailscale. Задержка и потери относятся к первому узлу проверки каждого роутера. Пропуски не учитываются.','Five-minute intervals. Online is the fraction of samples with Tailscale connected. Latency and loss use each router’s first probe target. Gaps are excluded.')}</p>
   ${peak?`<p class="mon-note" data-latency-scale>${t('Общая шкала задержки','Shared latency scale')} · 0–${fmt(scale,t(' мс',' ms'))}</p>`:''}
   <div class="form-actions"><button type="button" data-report>${t('Скачать отчёт','Download report')}</button></div>
   <table class="perf-compare"><thead><tr>${headers.map(x=>`<th scope="col">${x}</th>`).join('')}</tr></thead><tbody>${rows.join('')}</tbody></table>
   <p class="mon-note">${t('Ресурсы за последние пять минут. В столбце Tailscale указаны доля процессора и физическая память клиента.','Resources over the last five minutes. Tailscale shows the client’s CPU share and resident memory.')}</p>
   ${traces.length?'<h3>'+headers[6]+' · '+fmt(low,'')+'…'+fmt(high,' °C')+'</h3><div class="fleet-traces">'+traces.join('')+'</div>':''}`;
  const report=['TailscaleKeen · '+t('Последний час','Last hour'),...reports.map(line=>line.join(' · '))].join('\n');
  $('[data-report]',root).onclick=()=>{
   const a=document.createElement('a');
   a.href=URL.createObjectURL(new Blob([report+'\n'],{type:'text/plain;charset=utf-8'}));
   a.download='TailscaleKeen-'+new Date().toISOString().slice(0,10)+'.txt';
   a.click();setTimeout(()=>URL.revokeObjectURL(a.href),5000);
  };
 }
 return {history,fleet};
})();
