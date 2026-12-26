'use strict';

function chartKeyIndex(e,index,count){
 const next={Home:0,End:count-1,ArrowRight:index+1,ArrowLeft:index-1,ArrowUp:index+1,ArrowDown:index-1,PageUp:index+10,PageDown:index-10};
 if(!Object.hasOwn(next,e.key)||e.ctrlKey||e.altKey||e.metaKey)return null;
 e.preventDefault();
 return Math.max(0,Math.min(count-1,next[e.key]));
}

function chartPeriodLabel(at,step,end){
 const until=Math.min(at+step,end);
 if(until<=at)return date(at);
 const a=new Date(at*1000),b=new Date(until*1000);
 return date(at)+' – '+(a.toDateString()===b.toDateString()?b.toLocaleTimeString(panelLocale,{hour:'2-digit',minute:'2-digit'}):date(until));
}

// A ring of interval averages for the current page session only. No new
// timers or requests: use the same counters as the dashboard totals.
const panelTraffic = (() => {
 const span = 60000;
 let previous = null, rates = [], selected=null;
 const label = (ru,en)=>panelLanguage==='en'?en:ru;
 function reset(){
  previous=null;
  selected=null;
  rates=[];
 }
 function sample(dashboard,paint=true){
  const ts=dashboard?.tailscale, metrics=dashboard?.metrics;
  const rx=metrics?.rx_bytes,tx=metrics?.tx_bytes;
  if(ts?.backend_state!=='Running'||![rx,tx].every(n=>Number.isSafeInteger(n)&&n>=0)){
   reset();
  }else{
   const now=performance.now(), uptime=dashboard?.system?.uptime;
   const node=ts.self?.ID, tun=dashboard.config?.tun;
   const prior=previous;
   const elapsed=prior?now-prior.at:0;
   // Reopen with a baseline after losing a sample window, changing nodes
   // or resetting the interface. Never plot the counter itself as a rate.
   if(!prior||prior.node!==node||prior.tun!==tun||uptime<prior.uptime||
      rx<prior.rx||tx<prior.tx||elapsed>15000||elapsed<0){
    reset();
   }else if(elapsed<1000){
    return; // manual refresh bursts shouldn't skew the next interval
   }else{
    rates=rates.filter(x=>x.end>now-span);
    rates.push({start:prior.at,end:now,stamp:Date.now(),rx:(rx-prior.rx)*8000/elapsed,tx:(tx-prior.tx)*8000/elapsed});
    if(!rates.includes(selected))selected=null;
   }
   previous={at:now,rx,tx,node,tun,uptime};
  }
  // Focused dashboard controls may suppress a full panel render.
  const chart=paint&&document.getElementById('traffic-chart');
  if(chart){
   const focused=chart.querySelector('svg:focus');
   chart.innerHTML=content();
   if(focused)chart.querySelector('svg')?.focus({preventScroll:true});
  }
 }
 function display(bits){
  if(bits==null)return '—';
  const unit=Math.min(3,Math.floor(Math.log10(Math.max(1,bits))/3));
  const suffix=panelLanguage==='en'?['bit/s','kbit/s','Mbit/s','Gbit/s']:['бит/с','кбит/с','Мбит/с','Гбит/с'];
  return (bits/1000**unit).toLocaleString(panelLocale,{maximumSignificantDigits:3})+' '+suffix[unit];
 }
 function scale(){
  const peak=Math.max(1,...rates.flatMap(r=>[r.rx,r.tx]));
  const magnitude=10**Math.floor(Math.log10(peak));
  return [1,2,5,10].find(n=>n*magnitude>=peak)*magnitude;
 }
 function interval(item){
  const clock=ms=>new Date(ms).toLocaleTimeString(panelLocale,{hour:'2-digit',minute:'2-digit',second:'2-digit'});
  return clock(item.stamp-(item.end-item.start))+' – '+clock(item.stamp);
 }
 function reading(item){
  return interval(item)+', '+label('Приём','Download')+' '+display(item.rx)+', '+label('Передача','Upload')+' '+display(item.tx);
 }
 function marker(item){
  return 'M'+(600-(rates.at(-1).end-item.end)*600/span).toFixed(1)+' 0V100';
 }
 function plot(last,item){
  const top=scale(), origin=last.end-span;
  const x=ms=>Math.max(0,(ms-origin)*600/span).toFixed(1);
  const y=bits=>(100-bits*100/top).toFixed(2);
  const left=x(rates[0].start);
  function stroke(key){
   const path='M'+left+' '+y(rates[0][key])+rates.map(r=>' L'+x(r.end)+' '+y(r[key])).join('');
   return `<path class="traffic-area traffic-${key}" d="${path} L600 100 H${left} Z"/>
     <path class="traffic-line traffic-${key}" d="${path}"/>`;
  }
  const seconds=label(' с',' s');
  return `<div class="traffic-axis"><span>${display(top)}</span><span>${display(top/2)}</span><span>0</span></div>
   <div class="traffic-traces">
    <svg viewBox="0 0 600 100" preserveAspectRatio="none" role="slider" tabindex="0"
     aria-label="${label('Скорость за минуту','Speed over the last minute')}" aria-valuemin="1" aria-valuemax="${rates.length}"
     aria-valuenow="${rates.indexOf(item)+1}" aria-valuetext="${reading(item)}">
     <path class="traffic-grid" d="M0 0 H600 M0 25 H600 M0 50 H600 M0 75 H600 M0 100 H600 M0 0 V100 M150 0 V100 M300 0 V100 M450 0 V100 M600 0 V100"/>
     ${stroke('rx')}${stroke('tx')}<path class="traffic-cursor" d="${marker(item)}"/>
    </svg>
    <div class="traffic-ticks"><span>−60${seconds}</span><span>−30${seconds}</span><span>${label('Сейчас','Now')}</span></div>
   </div>`;
 }
 function content(){
  const latest=rates.at(-1),waiting=previous?label('Собираю данные о скорости…','Measuring traffic…'):label('Нет данных о трафике','Traffic data unavailable');
  const item=selected||latest;
  return `<figcaption>
   <strong>${label('Скорость за минуту','Speed over the last minute')}</strong>
   ${item?`<time>${interval(item)}</time>`:''}
   <span class="traffic-legend traffic-rx">${label('Приём','Download')} <b>${display(item?.rx)}</b></span>
   <span class="traffic-legend traffic-tx">${label('Передача','Upload')} <b>${display(item?.tx)}</b></span>
  </figcaption>
  ${latest?`<div class="traffic-plot">${plot(latest,item)}</div>`:`<div class="traffic-wait">${waiting}</div>`}`;
 }
 // The dashboard replaces the figure on each refresh. Delegate once.
 function inspect(e){
  const svg=e.target.closest?.('#traffic-chart svg');
  if(!svg||!rates.length)return;
  const last=rates.at(-1);
  let i;
  if(e.type==='keydown'){
   i=chartKeyIndex(e,rates.indexOf(selected||last),rates.length);
   if(i===null)return;
  }else if(e.type==='pointerout'){
   if(e.pointerType!=='mouse'||(e.relatedTarget instanceof Node&&svg.contains(e.relatedTarget)))return;
   i=rates.length-1;
  }else{
   const box=svg.getBoundingClientRect(),at=last.end-span*(box.right-e.clientX)/box.width;
   i=rates.findIndex(r=>r.end>=at);
   if(i<0)i=rates.length-1;
  }
  const item=rates[i],chart=svg.closest('figure');
  if(item===(selected||last))return;
  selected=item===last?null:item;
  chart.querySelector('time').textContent=interval(item);
  for(const key of ['rx','tx'])chart.querySelector('.traffic-'+key+' b').textContent=display(item[key]);
  svg.querySelector('.traffic-cursor').setAttribute('d',marker(item));
  svg.setAttribute('aria-valuenow',i+1);
  svg.setAttribute('aria-valuetext',reading(item));
 }
 for(const event of ['pointermove','pointerdown','pointerout','keydown'])document.addEventListener(event,inspect);
 function view(){
  return `<figure id="traffic-chart">${content()}</figure>`;
 }
 return {sample,reset,view};
})();

function sampleTraffic(dashboard,paint){panelTraffic.sample(dashboard,paint)}
function trafficView(){return panelTraffic.view()}
function resetTraffic(){
 panelTraffic.reset();
 document.getElementById('traffic-chart')?.replaceChildren();
}
