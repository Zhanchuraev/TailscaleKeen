'use strict';
(() => {
const $ = selector => document.querySelector(selector);
const app = $('#app'), modal = $('#modal'), menu = $('#actions'), note = $('#notice');
const base = '/drive-api/';
const escape = text => String(text ?? '').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'})[c]);
const nameHTML = text => `<bdi>${escape(text)}</bdi>`;
const leaf = path => path.split('/').pop();
const parent = path => path.split('/').slice(0,-1).join('/');
const join = (dir,name) => dir ? dir+'/'+name : name;
function pref(key,value) {
  try {
    if (value !== undefined) localStorage.setItem('cloud.'+key,value);
    return localStorage.getItem('cloud.'+key);
  } catch { return null; }
}
let lang = pref('lang') || (navigator.language.startsWith('ru')?'ru':'en');
let view = pref('view')==='grid'?'grid':'list', sort = 'name', desc = false;
let directory = '', section = 'files', query = '', items = [], session = {};
let listing, picker, preview, anchor, current, messageTimer, uploading, writing = false;
const t = (ru,en) => lang==='en'?en:ru;
const title = () => t('Облако','Cloud');
const category = () => ({
  files:t('Мои файлы','My files'), favorites:t('Избранное','Favorites'),
  shares:t('Публичные ссылки','Shared links'), trash:t('Корзина','Trash'), search:t('Поиск','Search')
})[section];
const icons = {
  files:'M3 8V6a2 2 0 0 1 2-2h5l3 3h6a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8Zm1 2h16',
  favorites:'M12 3 15 9l6.5 1-4.8 4.7 1.2 6.3-5.9-3-5.9 3 1.2-6.3L2.5 10 9 9Z',
  shares:'M9 15l6-6m-4-2 2.4-2.4a4.25 4.25 0 1 1 6 6L17 13m-4 4-2.4 2.4a4.25 4.25 0 0 1-6-6L7 11',
  trash:'M3.5 6h17M9 6V3h6v3m-10 0 1.3 13a2 2 0 0 0 2 2h7.4a2 2 0 0 0 2-2L19 6m-9 4v7m4-7v7',
  search:'M18 10.5A7.5 7.5 0 1 1 3 10.5a7.5 7.5 0 0 1 15 0Zm-2.2 5.3L21 21',
  cloud:'M6 18a4.5 4.5 0 0 1 0-9 6 6 0 0 1 11.6 1A4 4 0 0 1 18 18H6Z',
  upload:'M4 15v4a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-4M7 9l5-5 5 5m-5-5v11',
  download:'M4 15v4a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-4M7 10l5 5 5-5M12 4v11',
  mkdir:'M3 8V6a2 2 0 0 1 2-2h5l3 3h6a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8Zm6 5h6m-3-3v6',
  grid:'M4 4h6v6H4ZM14 4h6v6h-6ZM4 14h6v6H4Zm10 0h6v6h-6Z',
  list:'M4 6h1m4 0h11M4 12h1m4 0h11M4 18h1m4 0h11',
  reload:'M20 5v5h-5m5 0a8 8 0 1 0-.8 6.4',
  sort:'M4 6h10M4 11h7M4 16h4m9-10v13m-3-3 3 3 3-3',
  right:'m9 6 6 6-6 6',back:'M20 12H4m6-6-6 6 6 6',down:'m6 9 6 6 6-6',
  more:'M5 11a1 1 0 1 0 0 2 1 1 0 0 0 0-2m7 0a1 1 0 1 0 0 2 1 1 0 0 0 0-2m7 0a1 1 0 1 0 0 2 1 1 0 0 0 0-2',
  copy:'M9 9h11v11H9ZM4 15V4h11',
  restore:'M3 10a9 9 0 1 1 3.3 9M3 5v5h5m4-3v6l3 2',
  move:'M3 11V6a2 2 0 0 1 2-2h5l3 3h6a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2h-7M3 16h12m-4-4 4 4-4 4',
  rename:'M4 15 16 3l5 5L9 20l-6 1ZM13 6l5 5',
  open:'M13 4h7v7m0-7L10 14m9 0v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1h5',
  logout:'M10 4H5v16h5m5-13 5 5-5 5m5-5H9',
  moon:'M20.5 14.5A9 9 0 0 1 9.5 3.4a9 9 0 1 0 11 11.1Z',
  sun:'M17 12a5 5 0 1 1-10 0 5 5 0 0 1 10 0ZM12 2v2m0 16v2M2 12h2m16 0h2M5 5l1 1m12 12 1 1m0-14-1 1M6 18l-1 1',
  close:'M6 6l12 12M6 18 18 6',check:'m4 12 5 5L20 6',
  eye:'M2 12q10-16 20 0-10 16-20 0Zm13 0a3 3 0 1 1-6 0 3 3 0 0 1 6 0Z',
  hide:'M3 3l18 18M9 5q7-2 13 7l-3 4m-3 2Q8 22 2 12l4-5',
  image:'M3 5h18v14H3Zm0 11 5-5 5 5 3-3 5 5m-5-9h.1',
  video:'M3 6h12v12H3Zm12 4 6-4v12l-6-4',
  audio:'M8 16V6l12-3v11M8 9l12-3M8 16c-6-2-7 6-2 5q2-.4 2-5m12-2c-6-2-7 6-2 5q2-.4 2-5',
  text:'M5 3h10l4 4v14H5ZM14 3v5h5M9 12h6m-6 4h4',
  archive:'M3 5h18v4H3Zm2 4v11h14V9m-9 4h4',
  table:'M4 4h16v16H4Zm0 5h16M4 14h16m-10-5v11',
  globe:'M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0ZM3 12h18m-9-9q-8 9 0 18 8-9 0-18Z'
};
const icon = id => `<svg aria-hidden="true" class="i" viewBox="0 0 24 24"><path d="${icons[id]}"/></svg>`;
const shape = id => `<svg class="art" aria-hidden="true"><use href="#${id}-shape"/></svg>`;
const brand = () => `<div class="brand">${shape('brand')}<span>${title()}</span></div>`;
const button = (action,pic,label,style='',mini=false,extra='') => `<button type="button" class="${style}${mini?' icon':''}" data-do="${action}" title="${escape(label)}" aria-label="${escape(label)}" ${extra}>${pic?icon(pic):''}${mini?'':`<span>${escape(label)}</span>`}</button>`;
const tiny = (act,pic,label,cls='') => button(act,pic,label,cls,true);
const uploadLabel = () => t('Загрузить','Upload');
const cancel = () => button('cancel','',t('Отмена','Cancel'),'soft');
const close = () => tiny('cancel','close',t('Закрыть','Close'));
const shareLabel = () => t('Создать ссылку','Create link');
const status = (label) => `<p class="loading" role="status">${label||t('Загрузка…','Loading…')}</p>`;
function bytes(n) {
  if (!Number.isFinite(n)) return '—';
  const unit=Math.max(0,Math.min(5,Math.floor(Math.log(Math.max(1,n))/Math.log(1024))));
  return (n/1024**unit).toLocaleString(lang,{maximumFractionDigits:1})+' '+t(['Б','КБ','МБ','ГБ','ТБ','ПБ'],['B','KB','MB','GB','TB','PB'])[unit];
}
const date = stamp => stamp>0 ? new Date(stamp*1000).toLocaleString(lang,{day:'numeric',month:'short',year:'numeric',hour:'2-digit',minute:'2-digit'}) : '—';
function safeURL(raw) {
  if (typeof raw!=='string'||!raw) return '';
  try {
    const u = new URL(raw,location.origin);
    if (u.protocol==='https:' && !u.username && !u.password &&
      (/^https:\/\//i.test(raw) || (raw.startsWith('/') && u.origin===location.origin))) return u.href;
  } catch {}
  return '';
}
const source = (path,inline=false) => base+'file?'+new URLSearchParams(inline?{path,preview:'1'}:{path});
function message(code) {
  return ({
    auth:t('Проверьте логин и пароль.','Check your username and password.'),
    forbidden:t('Недостаточно прав для этого действия.','You do not have permission for this action.'),
    conflict:t('Файл с таким именем уже есть или данные изменились.','The name is taken or the item has changed.'),
    invalid:t('Проверьте имя и параметры.','Check the name and settings.'),
    missing:t('Файл или папка недоступны. Обновите список.','Item unavailable. Refresh the list.'),
    quota:t('В хранилище недостаточно места.','Not enough storage space.'),
    busy:t('Облако занято. Повторите попытку позже.','Cloud is busy. Please try again later.'),
    network:t('Нет связи с облаком. Проверьте подключение.','Unable to reach the cloud. Check your connection.'),
    cancelled:t('Загрузка отменена.','Upload cancelled.'),
    failed:t('Не удалось выполнить действие. Проверьте состояние файлов.','Operation failed. Check your files.')
  })[code]||t('Не удалось выполнить действие.','Operation failed.');
}
function tell(text, error=false) {
  clearTimeout(messageTimer);
  note.textContent=text;note.className=error?'error':'';
  note.hidden=false;messageTimer=setTimeout(()=>{note.hidden=true},error?7000:3600);
}
function reject(status,data) {
  if (status===401 && session.authenticated) {
    loginPage(t('Войдите в облако заново.','Please sign in again.'));
    void init(t('Войдите в облако заново.','Please sign in again.'));
  }
  return new Error(data?.error||({401:'auth',403:'forbidden',404:'missing',409:'conflict',413:'quota',507:'quota'})[status]||'failed');
}
async function request(op,{body,params,signal}={}) {
  const url=base+op+(params?'?'+new URLSearchParams(params):'');
  const options={cache:'no-store',mode:'same-origin',referrerPolicy:'same-origin',redirect:'error',signal:signal||AbortSignal.timeout(45000)};
  if (body) Object.assign(options,{method:'POST',headers:{'Content-Type':'application/json','X-CSRF-Token':session.csrf},body:JSON.stringify(body)});
  let resp;
  try {resp=await fetch(url,options)} catch(e) {throw new Error('network')}
  let data;
  try {data=await resp.json()} catch {}
  if (!resp.ok || !data || data.ok===false) throw reject(resp.status,data);
  return data;
}
function reset() {
  listing?.abort(); picker?.abort(); preview?.abort(); uploading?.abort();
  menu.hidePopover(); modal.close(); modal.replaceChildren(); menu.replaceChildren();
  note.hidden=true; section='files'; directory=query=''; items=[]; current=null;
}
const isDark = () => (document.documentElement.dataset.theme || (matchMedia('(prefers-color-scheme:dark)').matches?'dark':'light'))==='dark';
function prefs() {
  return `${tiny('theme',isDark()?'sun':'moon',isDark()?t('Светлая тема','Light theme'):t('Тёмная тема','Dark theme'))}${button('lang','globe',t('EN','RU'),'lang')}`;
}
function loginPage(error='') {
  reset();
  session.authenticated=false;
  document.title=title();
  app.className='welcome';
  const legacy=safeURL(session.legacy);
  app.innerHTML=`<div class="auth-prefs">${prefs()}</div>
    <section class="auth-card">
      ${brand()}<h1>${t('Вход в облако','Sign in to your cloud')}</h1>
      <form id="login">
        <label>${t('Логин','Username')}<input name="username" autocomplete="username" autocapitalize="none" spellcheck="false" required></label>
        <label>${t('Пароль','Password')}<span class="secret"><input type="password" name="password" autocomplete="current-password" required>
        ${tiny('reveal','eye',t('Показать пароль','Show password'))}</span></label>
        <p class="issue" role="alert">${escape(error)}</p>
        <button type="submit" class="primary">${t('Войти','Sign in')}</button>
      </form>
      ${legacy?`<a class="secondary" href="${escape(legacy)}" rel="noreferrer">${t('Классический вход','Classic sign-in')}${icon('open')}</a>`:''}
    </section>`;
  $('#login').onsubmit=async e=>{
    e.preventDefault();
    const form=e.target, submit=form.querySelector('button[type=submit]');
    if (submit.disabled) return;
    submit.disabled=true;
    const fields=form.elements;
    try {
      await request('login',{body:{username:fields.username.value.trim(),password:fields.password.value}});
      await init();
    } catch (e) {
      fields.password.value='';
      if(e.message==='forbidden') {await init(t('Войдите в облако заново.','Please sign in again.'));return}
      form.querySelector('.issue').textContent=message(e.message);
      fields.password.focus();
    } finally {submit.disabled=false}
  };
}
async function init(error='') {
  try {
    session=await request('session');
    if (!pref('lang') && ['ru','en'].includes(session.lang)) lang=session.lang;
    document.documentElement.lang=lang;
    if (session.authenticated) openDrive();
    else loginPage(error);
  } catch (e) {
    reset(); session={};
    app.className='welcome';
    app.innerHTML=`<section class="auth-card">${brand()}<p>${message(e.message)}</p>${button('retry','reload',t('Повторить','Try again'),'primary')}</section>`;
  }
}

function storage() {
  const {used,quota}=session;
  if (!Number.isFinite(used)||used<0) return '';
  const limited=quota>0 && Number.isFinite(quota);
  return `<aside class="usage">${icon('cloud')}<b>${t('Хранилище','Storage')}</b>
    ${limited?`<progress value="${used}" max="${quota}" aria-label="${t('Использовано','Used')}"></progress>`:''}
    <span>${limited?bytes(used)+t(' из ',' of ')+bytes(quota):t('Занято ','Used ')+bytes(used)}</span></aside>`;
}
function openDrive() {
  reset();
  app.className='drive';
  const user=String(session.user||''), avatar=escape(Array.from(user)[0]?.toUpperCase()||'•');
  app.innerHTML=`<header>
    ${brand()}
    <form id="search" role="search">
      <button type="submit" class="icon" aria-label="${t('Искать','Search')}">${icon('search')}</button>
      <input type="search" id="query" autocomplete="off" maxlength="160" placeholder="${t('Поиск по облаку','Search the cloud')}" aria-label="${t('Поиск по облаку','Search the cloud')}">
      ${tiny('clear','close',t('Очистить','Clear'))}<kbd>/</kbd>
    </form>
    <div class="top-tools">${tiny('search','search',t('Поиск','Search'),'phone')}<div class="desktop">${prefs()}</div>
      <button type="button" class="avatar" data-do="profile" aria-label="${t('Аккаунт','Account')}" title="${escape(user)}" aria-haspopup="true">${avatar}</button>
    </div>
  </header>
  <div class="rail">
    ${button('upload','upload',uploadLabel(),'primary desktop')}
    <nav>${button('files','files',t('Мои файлы','My files'))}${button('favorites','favorites',t('Избранное','Favorites'))}
    ${session.canShare?button('shares','shares',t('Ссылки','Links')):''}${button('trash','trash',t('Корзина','Trash'))}</nav>
    <div id="storage">${storage()}</div>
  </div>
  <section id="workspace">
    <div id="heading"></div>
    <div id="listing"></div>
    <div id="drop-layer" hidden>${icon('upload')}${t('Отпустите файлы для загрузки','Drop files here to upload')}</div>
  </section>
  <input id="upload" type="file" multiple hidden>
  <div id="transfer" hidden></div>`;
  $('#search').onsubmit=e=>{
    e.preventDefault();
    const q=$('#query').value.trim();
    if (q) navigate('search',q);
    else if (section==='search') navigate('files');
  };
  $('#query').onkeydown=e=>{if(e.key==='Escape'){e.preventDefault();clearSearch()}};
  $('#upload').onchange=e=>{
    const files=[...e.target.files];
    e.target.value='';
    if(files.length)void send(files);
  };
  enter();
}
function clearSearch() {
  $('#query').value='';
  $('header').classList.remove('searching');
  if (section==='search') navigate('files');
}
function navigate(page,path='') {
  const hash='#'+page+(path?'/'+encodeURIComponent(path):'');
  if (location.hash===hash)enter();
  else location.hash=hash;
}
function enter() {
  if (!session.authenticated||!$('#listing')) return;
  menu.hidePopover();
  if (modal.open&&!writing) modal.close();
  const [,page,part]=/^#([a-z]+)(?:\/(.*))?$/.exec(location.hash)||[];
  let path='';
  try {path=decodeURIComponent(part||'')} catch {}
  section=['files','favorites','trash','search'].includes(page)||(page==='shares'&&session.canShare)?page:'files';
  if (section==='search'&&!path.trim()) section='files';
  directory=section==='files'?path:'';
  query=section==='search'?path:'';
  $('#query').value=query;
  $('#query').blur();
  $('header').classList.toggle('searching', !!query);
  for(const a of document.querySelectorAll('nav button')){
    if(a.dataset.do===section)a.setAttribute('aria-current','page');
    else a.removeAttribute('aria-current');
  }
  $('header').classList.toggle('nofiles',section!=='files');
  const up=$('.rail [data-do=upload]');
  up.disabled=!!uploading;
  up.title=section==='files'?uploadLabel():t('Загрузить в «Мои файлы»','Upload to My files');
  document.title=(directory?leaf(directory):category())+' · '+title();
  $('#workspace').scrollTop=0;
  load();
}
function crumbs(path) {
  const parts=path?path.split('/'):[];
  let out=`<button type="button" data-do="files">${t('Мои файлы','My files')}</button>`;
  if(parts.length>2)out+=`${icon('right')}<button type="button" data-do="ancestors" aria-label="${t('Путь к папке','Folder path')}">…</button>`;
  if(parts.length>1)out+=`${icon('right')}<button type="button" data-do="parent" title="${escape(parent(path))}">${nameHTML(parts.at(-2))}</button>`;
  return out;
}
function controls() {
  const path=directory||query;
  const sortNames=[['name',t('Имя','Name')],['size',t('Размер','Size')],['date',section==='shares'?t('Истекает','Expires'):t('Дата','Date')]];
  const mode=(m,label)=>button(m,m,label,'',true,`aria-pressed="${view===m}"`);
  const allowGrid=!['trash','shares'].includes(section);
  $('#heading').innerHTML=`<div class="title-row">
    <div class="title">
      ${directory?`<div class="crumbs">${crumbs(directory)}</div>`:''}
      <h1 title="${escape(path)}">${directory?nameHTML(leaf(directory)):query?category()+' · '+nameHTML(query):category()}</h1>
    </div>
    <div class="tools">${section==='files'?button('mkdir','mkdir',t('Новая папка','New folder'),'soft responsive')+
     tiny('upload','upload',uploadLabel(),'primary phone'):''}${tiny('refresh','reload',t('Обновить','Refresh'))}</div>
  </div>
  <div class="sub-row">
    <span id="count" aria-live="polite"></span>
    <div class="tools">
      <label class="sort">${icon('sort')}<span>${sortNames.find(i=>i[0]===sort)?.[1]}</span>${icon('down')}
        <select id="sort" aria-label="${t('Сортировка','Sort')}">${sortNames.filter(v=>section!=='shares'||v[0]!=='size').map(([key,label])=>
        [false,true].map(reverse=>`<option value="${key+(reverse?'-':'+')}" ${sort===key&&reverse===desc?'selected':''}>${label} ${reverse?'↓':'↑'}</option>`).join('')).join('')}</select>
      </label>
      ${allowGrid?`<div class="toggle">${mode('list',t('Список','List'))}${mode('grid',t('Плитка','Grid'))}</div>`:''}
    </div>
  </div>`;
  $('#sort').onchange=e=>{
    sort=e.target.value.slice(0,-1);
    desc=e.target.value.endsWith('-');
    draw();
    $('#sort').focus();
  };
  const upload=$('#heading [data-do=upload]');
  if(upload) upload.disabled=!!uploading;
}
let truncated=false;
async function load() {
  listing?.abort();
  listing=new AbortController();
  const {signal}=listing;
  items=[];truncated=false;
  if (section==='shares'&&sort==='size') sort='date';
  controls();
  const list=$('#listing');
  list.innerHTML=status();
  try {
    const data=await request(section==='files'?'list':section,{params:section==='files'?{path:directory}:section==='search'?{q:query}:null,signal:AbortSignal.any([signal,AbortSignal.timeout(60000)])});
    if (signal.aborted) return;
    items=Array.isArray(data.items)?data.items.map(i=>({...i,name:i.name||leaf(i.path)})):[];
    truncated=!!data.truncated;
    draw();
  } catch(e) {
    if(!signal.aborted)list.innerHTML=empty('reload',message(e.message),button('refresh','reload',t('Повторить','Try again'),'soft'));
  }
}
function fileKind(name) {
  const ext=name.includes('.')?name.split('.').at(-1).toLowerCase():'';
  if(/^(jpg|jpeg|png|gif|webp|avif)$/.test(ext))return 'image';
  if(/^(mp4|mov|webm)$/.test(ext))return 'video';
  if(/^(m4a|mp3|wav|flac|ogg|aac)$/.test(ext))return 'audio';
  if(ext==='pdf')return 'pdf';
  if(/^(csv|xlsx?|ods)$/.test(ext))return 'table';
  if(/^(zip|tar|7z|rar|gz|bz2|xz)$/.test(ext))return 'archive';
  if(/^(txt|md|log|json)$/.test(ext))return 'text';
  return 'file';
}
function graphic(item,grid,idx) {
  if(item.folder)return shape('folder');
  const kind=fileKind(item.name);
  const image=grid&&kind==='image'&&idx<80&&item.size>0&&item.size<=2*1024*1024;
  return `<span class="file-icon ${kind}">${kind==='pdf'?'<b>PDF</b>':icon(kind==='file'?'text':kind)}</span>${image?`<img loading="lazy" decoding="async" alt="" src="${escape(source(item.path,true))}">`:''}`;
}
function empty(pic,label,detail) {
  return `<div class="empty"><div class="empty-icon">${pic==='files'?shape('folder'):icon(pic)}</div>
  <h2>${escape(label)}</h2>${detail}</div>`;
}
function emptyState() {
  if (section==='files')return empty('files',t('Здесь пока пусто','This folder is empty'),
    `<p>${t('Перетащите файлы сюда или выберите их на устройстве.','Drop files here or choose them from your device.')}</p>${button('upload','upload',uploadLabel(),'primary')}`);
  const [label,hint]=({
    favorites:[t('Пока нет избранного','No favorites yet'),t('Нажмите звезду рядом с файлом или папкой.','Select the star next to a file or folder.')],
    trash:[t('Корзина пуста','Trash is empty'),t('Здесь появятся удалённые файлы и папки.','Deleted files and folders appear here.')],
    shares:[t('Нет публичных ссылок','No shared links'),t('Откройте меню файла и выберите «Создать ссылку».','Open a file menu and choose Create link.')],
    search:[t('Ничего не найдено','No results'),t('Попробуйте другое имя.','Try another name.')]
  })[section];
  return empty(section,label,`<p>${hint}</p>`);
}
function row(item,i,grid) {
  const link=section==='shares', removed=section==='trash', normal=!link&&!removed;
  const sub=section==='files'?'':parent(item.path)||t('Мои файлы','My files');
  const when=link?item.expires:item.modified;
  const size=item.folder?t('Папка','Folder'):bytes(item.size);
  const stamp=grid&&when>0?new Date(when*1000).toLocaleDateString(lang,{day:'numeric',month:'short'}):date(when);
  const info=(link?t('До ','Until '):size+' · ')+stamp;
  const star=tiny('favorite','favorites',item.favorite?t('Из избранного','Remove from favorites'):t('В избранное','Add to favorites'),item.favorite?'star on':'star');
  const name=`<span class="visual">${graphic(item,grid,i)}</span><span class="filename">${nameHTML(item.name)}
    ${sub?`<small>${nameHTML(sub)}</small>`:''}<small class="quick-info">${info}</small></span>`;
  return `<li data-index="${i}">
    ${normal?`<button data-do="open" class="entry" title="${escape(item.path)}">${name}</button>`:
    `<div class="entry" title="${escape(item.path)}">${name}</div>`}
    ${!link?`<span class="size">${size}</span>`:''}
    <span class="date">${date(when)}</span>
    <div class="actions">
      ${normal?star:link?tiny('copy','copy',t('Копировать ссылку','Copy link')):tiny('restore','restore',t('Восстановить','Restore'))}
      ${tiny('more','more',t('Действия','Actions'))}
    </div>
  </li>`;
}
function draw() {
  controls();
  const grid=view==='grid'&&!['trash','shares'].includes(section), link=section==='shares';
  const cmp=new Intl.Collator(lang,{numeric:true,sensitivity:'base'});
  items.sort((a,b)=>{
    const byName=cmp.compare(a.name,b.name);
    const diff=sort==='date'?((a.expires||a.modified||0)-(b.expires||b.modified||0)):sort==='size'?((a.size||0)-(b.size||0)):byName;
    return (Number(!!b.folder)-Number(!!a.folder))||(desc?-1:1)*(diff||byName);
  });
  const col=(s,label)=>button('sort-'+s,'',label+(s===sort?(desc?' ↓':' ↑'):''),'col');
  const count=items.length;
  $('#count').textContent=t('Объектов','Items')+' · '+count+(truncated?'+':'');
  $('#listing').innerHTML=`${truncated?`<p class="warning">${t('Показана только часть списка. Уточните поиск.','Only part of the list is shown. Refine your search.')}</p>`:''}
    ${count?`<div class="${grid?'tiles':'rows'}${link?' shared':''}">
      ${!grid?`<div class="columns">${col('name',t('Имя','Name'))}${link?'':col('size',t('Размер','Size'))}${col('date',link?t('Истекает','Expires'):t('Изменено','Modified'))}</div>`:''}
      <ul>${items.map((item,i)=>row(item,i,grid)).join('')}</ul></div>`:emptyState()}`;
}

function popup(target,body) {
  menu.hidePopover();
  anchor=target;
  menu.innerHTML=body;
  menu.showPopover();
  const r=target.getBoundingClientRect(),width=menu.offsetWidth,height=menu.offsetHeight;
  const x=Math.max(8,Math.min(innerWidth-width-8,r.right-width));
  const y=Math.max(8,Math.min(innerHeight-height-8,r.bottom+height+6<innerHeight?r.bottom+6:r.top-height-6));
  menu.style.left=x+'px';menu.style.top=y+'px';
  menu.querySelector('button,a')?.focus({preventScroll:true});
}
function profile(el) {
  const legacy=safeURL(session.legacy);
  popup(el,`<div class="user">${nameHTML(session.user)}${storage()}</div>
    <div class="phone">${prefs()}</div>
    ${legacy?`<a href="${escape(legacy)}" rel="noreferrer" target="_blank">${icon('open')}${t('Классический вход','Classic sign-in')}</a>`:''}
    ${button('logout','logout',t('Выйти','Sign out'))}`);
}
function options(el) {
  const file=!current.folder, trash=section==='trash', link=section==='shares';
  const fg=t('Восстановить','Restore');
  popup(el,`<div class="popup-title">${nameHTML(current.name)}</div>`+(trash?
    button('restore','restore',fg)+button('purge','trash',t('Удалить навсегда','Delete forever'),'danger-text'):
    link?button('copy','copy',t('Копировать ссылку','Copy link'))+button('revoke','trash',t('Отозвать ссылку','Revoke link'),'danger-text'):
    (file?button('download','download',t('Скачать','Download')):'')+
    (file&&session.canShare?button('share','shares',shareLabel()):'')+
    (file?button('versions','restore',t('История версий','Version history')):'')+
    (section!=='files'?button('location','files',t('Открыть папку','Show in folder')):'')+
    button('rename','rename',t('Переименовать','Rename'))+
    button('move','move',t('Переместить','Move'))+
    button('remove','trash',t('В корзину','Move to trash'),'danger-text')));
}
function dialog(title,content,submit,style='',confirmClass='primary') {
  modal.className=style;
  modal.innerHTML=`<div class="dialog-top"><h2 id="dialog-title">${escape(title)}</h2>${close()}</div>
    <form id="action-form">${content}
      <p class="issue" role="alert"></p>
      ${submit?`<footer>${cancel()}<button type="submit" class="${confirmClass}">${escape(submit)}</button></footer>`:''}
    </form>`;
  if (!modal.open)modal.showModal();
  const form=$('#action-form');
  form.onsubmit=e=>e.preventDefault();
  return form;
}
function closeDialog() {
  picker?.abort();preview?.abort();
  modal.close();modal.replaceChildren();
}
modal.oncancel=e=>{e.preventDefault();if(!writing)closeDialog()};
async function mutate(op,body,success,after) {
  if(writing)return;
  writing=true;
  const form=$('#action-form');
  if (form)form.inert=true;
  try {
    const data=await request(op,{body});
    if (modal.open)closeDialog();
    if (success)tell(success);
    if (after)after(data);
    void load();
    if (['purge','restore-version'].includes(op))refreshStorage();
  } catch(e) {
    if (form?.isConnected)form.querySelector('.issue').textContent=message(e.message);
    else if(session.authenticated)tell(message(e.message),true);
  } finally {writing=false;if(form)form.inert=false}
}
function actionDialog(act) {
  const item=current;
  const title=act==='mkdir'?t('Новая папка','New folder'):t('Переименовать','Rename');
  const label=act==='mkdir'?t('Имя папки','Folder name'):t('Новое имя','New name');
  const form=dialog(title,`<label>${label}<input autocomplete="off" name="filename" maxlength="255" required autofocus></label>`,
    act==='mkdir'?t('Создать','Create'):t('Сохранить','Save'));
  const field=form.elements.filename;
  const dir=act==='mkdir'?directory:parent(item.path);
  if(act==='rename'){
    field.value=item.name;
    const dot=item.name.lastIndexOf('.');
    field.setSelectionRange(0,item.folder||dot<=0?item.name.length:dot);
  }
  form.onsubmit=e=>{
    e.preventDefault();
    const name=field.value.trim();
    if(!name||name==='.'||name==='..'||/[/\\\u0000-\u001f]/.test(name)){
      form.querySelector('.issue').textContent=message('invalid');
      return;
    }
    const path=join(dir,name);
    if(act==='mkdir')void mutate('mkdir',{path},t('Папка создана','Folder created'));
    else if(path===item.path)closeDialog();
    else void mutate('move',{path:item.path,to:path},t('Имя изменено','Renamed'));
  };
}
function confirmAction(action,item) {
  const {path,id}=item;
  const [title,explain,btn,body,done,op]=({
    remove:[t('Переместить в корзину?','Move to trash?'),'',t('В корзину','Move to trash'),{path},t('Перемещено в корзину','Moved to trash'),'trash'],
    purge:[t('Удалить навсегда?','Delete forever?'),t('Восстановить объект из корзины будет нельзя.','This item cannot be recovered from Trash.'),t('Удалить','Delete'),{id},t('Удалено','Deleted')],
    revoke:[t('Отозвать ссылку?','Revoke link?'),t('Файл останется в облаке.','The file will stay in your cloud.'),t('Отозвать','Revoke'),{id},t('Ссылка отозвана','Link revoked')],
    'restore-version':[t('Восстановить версию?','Restore version?'),date(item.modified)+' · '+bytes(item.size),t('Восстановить','Restore'),{id,path},t('Версия восстановлена','Version restored')]
  })[action];
  const form=dialog(title,`<p>${nameHTML(path)}</p>${explain?`<p class="hint">${escape(explain)}</p>`:''}`,btn,'',action==='restore-version'?'primary':'danger');
  form.onsubmit=e=>{e.preventDefault();void mutate(op||action,body,done)};
}
function moveDialog() {
  const item=current;
  const form=dialog(t('Переместить','Move'),`<p>${nameHTML(item.name)}</p><div id="target"></div>`,t('Переместить сюда','Move here'));
  const target=$('#target'), submit=form.querySelector('button[type=submit]');
  let destination='';
  const pick=async path=>{
    picker?.abort();
    picker=new AbortController();
    const {signal}=picker;
    submit.disabled=true;
    target.innerHTML=status();
    try{
      const data=await request('list',{params:{path},signal:AbortSignal.any([signal,AbortSignal.timeout(45000)])});
      if(signal.aborted)return;
      const dirs=(data.items||[]).filter(f=>f.folder&&f.path!==item.path).sort((a,b)=>a.name.localeCompare(b.name,lang));
      target.innerHTML=`<div class="picker-head">${path?tiny('up','back',t('На уровень выше','Up one level')):''}${nameHTML(path||t('Мои файлы','My files'))}</div>
        <div class="picker-list">${dirs.map((f,i)=>button('pick','files',f.name,'',false,`data-folder="${i}"`)).join('')||`<p class="hint">${t('Нет вложенных папок','No subfolders')}</p>`}</div>
        ${data.truncated?`<p class="warning">${t('Показана только часть папок','Only some folders are shown')}</p>`:''}`;
      target.onclick=e=>{
        const el=e.target.closest('button');
        if(el)void pick(el.dataset.do==='up'?parent(path):dirs[el.dataset.folder].path);
      };
      destination=path;
      submit.disabled=path===parent(item.path);
    }catch(e){if(!signal.aborted)target.textContent=message(e.message)}
  };
  form.onsubmit=e=>{e.preventDefault();if(!submit.disabled)void mutate('move',{path:item.path,to:join(destination,item.name)},t('Перемещено','Moved'))};
  void pick('');
}
async function versions() {
  const item=current;
  const form=dialog(t('История версий','Version history'),`<p>${nameHTML(item.path)}</p><div id="history">${status()}</div>`);
  const target=form.querySelector('#history');
  try {
    const {items:rows,truncated}=await request('versions',{params:{path:item.path}});
    if(!target.isConnected)return;
    target.innerHTML=(rows||[]).map((v,i)=>`<div class="history-row"><div>${date(v.modified)}<small>${bytes(v.size)}</small></div>
      ${button('version','restore',t('Восстановить','Restore'),'soft',false,`data-version="${i}"`)}</div>`).join('')||
      `<p class="hint">${t('Сохранённых версий пока нет.','No saved versions yet.')}</p>`;
    if(truncated)target.insertAdjacentHTML('beforeend',`<p class="warning">${t('Показана часть версий','Only some versions are shown')}</p>`);
    target.onclick=e=>{
      const index=e.target.closest('button')?.dataset.version;
      if(index!==undefined)confirmAction('restore-version',{...rows[index],path:item.path});
    };
  } catch(e){target.textContent=message(e.message)}
}
function shareDialog() {
  const item=current;
  const form=dialog(shareLabel(),`<p>${nameHTML(item.name)}</p><label>${t('Срок действия, дней','Expires in days')}
    <input type="number" min="1" max="30" step="1" value="7" name="days" required></label>
    <p class="hint">${t('Любой, у кого есть ссылка, сможет скачать файл. Ссылку можно отозвать.','Anyone with this link can download the file. You can revoke the link at any time.')}</p>`,shareLabel());
  form.onsubmit=e=>{
    e.preventDefault();
    void mutate('share',{path:item.path,days:form.elements.days.valueAsNumber},'',({url})=>linkDialog(url));
  };
}
function linkDialog(value) {
  const url=safeURL(value);
  if(!url){tell(message('invalid'),true);return}
  const form=dialog(t('Публичная ссылка','Shared link'),`<input aria-label="URL" value="${escape(url)}" readonly>
    <footer>${button('copy-value','copy',t('Копировать','Copy'),'primary')}</footer>`);
  const input=form.querySelector('input');
  input.onclick=()=>input.select();
  form.querySelector('button').onclick=async e=>{
    e.target.closest('button').disabled=true;
    try {
      await navigator.clipboard.writeText(url);
      if (form.isConnected) {closeDialog();tell(t('Ссылка скопирована','Link copied'))}
    } catch {
      input.select();
      form.querySelector('.issue').textContent=t('Скопируйте выделенную ссылку.','Copy the selected link.');
      form.querySelector('button').disabled=false;
    }
  };
}
function download() {
  const a=document.createElement('a');
  a.href=source(current.path);a.download=current.name;
  document.body.append(a);a.click();a.remove();
}
async function showFile(item) {
  const kind=fileKind(item.name), src=source(item.path,true);
  const form=dialog(item.name,`<div id="viewer"></div><footer><span>${bytes(item.size)}</span>${button('download','download',t('Скачать','Download'),'primary')}</footer>`,null,'preview');
  const viewer=form.querySelector('#viewer');
  const noPreview=()=>viewer.innerHTML=`${graphic(item,false)}<p>${t('Предпросмотр недоступен. Скачайте файл, чтобы открыть его на устройстве.','No preview available. Download the file to open it on your device.')}</p>`;
  if (['image','video','audio','pdf'].includes(kind)) {
    const media=document.createElement(({image:'img',pdf:'iframe'})[kind]||kind);
    media.addEventListener('error',noPreview,{once:true});
    if(kind==='image')media.alt=item.name;
    else if(kind==='pdf')media.title=item.name;
    else {media.controls=true;media.preload='metadata';media.setAttribute('playsinline','')}
    media.src=src;viewer.append(media);
  } else if ((kind==='text'||/\.csv$/i.test(item.name))&&item.size<=1024*1024) {
    preview=new AbortController();
    viewer.innerHTML=status();
    try{
      const resp=await fetch(src,{cache:'no-store',mode:'same-origin',redirect:'error',signal:AbortSignal.any([preview.signal,AbortSignal.timeout(20000)])});
      if(!resp.ok || !resp.body)throw Error();
      const reader=resp.body.getReader(), chunks=[];
      let bytesRead=0;
      for(;;){
        const {done,value}=await reader.read();
        if(done)break;
        bytesRead+=value.byteLength;
        if(bytesRead>1024*1024){void reader.cancel();throw Error()}
        chunks.push(value);
      }
      const pre=document.createElement('pre');
      pre.textContent=await new Blob(chunks).text();
      viewer.replaceChildren(pre);
    }catch{noPreview()}
  } else noPreview();
}

async function refreshStorage() {
  const who=session;
  try {
    const data=await request('session');
    if(who!==session)return;
    if(!data.authenticated){session=data;loginPage();return}
    session.used=data.used;
    session.quota=data.quota;
    $('#storage').innerHTML=storage();
  } catch {}
}
function put(file,path,replace,signal,onProgress) {
  return new Promise((resolve,rejectUpload)=>{
    const req=new XMLHttpRequest();
    const params=new URLSearchParams({path});
    if(replace)params.set('replace','1');
    req.open('POST',base+'upload?'+params);
    req.responseType='json';
    req.setRequestHeader('X-CSRF-Token',session.csrf);
    req.setRequestHeader('Content-Type','application/octet-stream');
    req.upload.onprogress=e=>{if(e.lengthComputable)onProgress(e.loaded,e.total)};
    req.onload=()=>{
      if(req.status>=200&&req.status<300&&req.response?.ok===true)resolve();
      else rejectUpload(reject(req.status,req.response));
    };
    req.onabort=()=>rejectUpload(new Error('cancelled'));
    req.onerror=()=>rejectUpload(new Error('network'));
    const stop=()=>req.abort();
    signal.addEventListener('abort',stop,{once:true});
    req.onloadend=()=>signal.removeEventListener('abort',stop);
    if(signal.aborted)rejectUpload(new Error('cancelled'));
    else req.send(file);
  });
}
async function send(files) {
  if(!files.length||uploading||writing||!session.authenticated)return;
  const dir=section==='files'?directory:'';
  const owner=session, box=$('#transfer');
  const batch=uploading=new AbortController();
  box.hidden=false;
  box.innerHTML=`<div><span></span><progress></progress></div>${tiny('stop','close',t('Прервать загрузку','Cancel upload'))}`;
  const label=box.querySelector('span'), bar=box.querySelector('progress');
  document.querySelectorAll('[data-do=upload]').forEach(b=>b.disabled=true);
  let count=0,skipped=0,err='';
  try {
    for(const file of files) {
      if(batch.signal.aborted)throw new Error('cancelled');
      if(!file.name||/[/\\]/.test(file.name))throw new Error('invalid');
      label.textContent=`${count+skipped+1} / ${files.length} · ${file.name}`;
      bar.removeAttribute('value');
      const path=join(dir,file.name);
      const start=replace=>put(file,path,replace,batch.signal,(done,total)=>{bar.max=Math.max(1,total);bar.value=done});
      try {await start(false)}
      catch(e){
        if(e.message!=='conflict')throw e;
        if(!confirm(t('Заменить существующий файл?','Replace the existing file?')+'\n'+path)){skipped++;continue}
        await start(true);
      }
      count++;
    }
  } catch(e){err=message(e.message)}
  finally {
    box.hidden=true;
    uploading=null;
    if(owner===session&&session.authenticated){
      document.querySelectorAll('[data-do=upload]').forEach(b=>b.disabled=false);
      const details=`${t('Загружено','Uploaded')} ${count} / ${files.length}`;
      tell((err?err+' ':'')+details+(skipped?' · '+t('Пропущено ','Skipped ')+skipped:''),!!err);
      void load();void refreshStorage();
    }
  }
}
function beginUpload(files) {
  if(!uploading&&!writing&&files.length)void send(files);
}
function fileDrag(e) {
  return e.dataTransfer?.types.includes('Files')&&session.authenticated&&!modal.open&&!uploading;
}
document.addEventListener('dragover',e=>{
  if(!e.dataTransfer?.types.includes('Files'))return;
  e.preventDefault();
  e.dataTransfer.dropEffect=fileDrag(e)&&section==='files'?'copy':'none';
  if(fileDrag(e)&&section==='files')$('#drop-layer').hidden=false;
});
document.addEventListener('dragleave',e=>{
  if(!e.relatedTarget&&$('#drop-layer'))$('#drop-layer').hidden=true;
});
document.addEventListener('drop',e=>{
  if(!e.dataTransfer?.types.includes('Files'))return;
  e.preventDefault();
  if($('#drop-layer'))$('#drop-layer').hidden=true;
  if(!fileDrag(e)||section!=='files')return;
  if([...e.dataTransfer.items].some(i=>i.webkitGetAsEntry?.()?.isDirectory)){
    tell(t('Выберите отдельные файлы для загрузки.','Choose individual files to upload.'),true);return;
  }
  beginUpload([...e.dataTransfer.files]);
});
async function exit() {
  if(uploading&&!confirm(t('Прервать загрузку и выйти?','Cancel the upload and sign out?')))return;
  uploading?.abort();
  writing=true;
  try {
    await request('logout',{body:{}});
    reset();
    history.replaceState(null,'',location.pathname);
    session={};
    app.innerHTML=status();
    await init();
  }catch(e){if(session.authenticated)tell(message(e.message),true)}
  finally{writing=false}
}
function toggleTheme() {
  const next=isDark()?'light':'dark';
  pref('theme',next);
  document.documentElement.dataset.theme=next;
  document.querySelectorAll('[data-do=theme]').forEach(el=>{
    el.title=t(next==='dark'?'Светлая тема':'Тёмная тема',next==='dark'?'Light theme':'Dark theme');
    el.setAttribute('aria-label',el.title);
    el.innerHTML=icon(next==='dark'?'sun':'moon');
  });
}
document.addEventListener('click',e=>{
  const target=e.target.closest('button[data-do]');
  if(!target||target.disabled)return;
  const action=target.dataset.do;
  if(action==='stop'){uploading?.abort();return}
  if(writing)return;
  if(menu.contains(target))menu.hidePopover();
  const index=target.closest('[data-index]')?.dataset.index;
  if(index!==undefined)current=items[index];
  if(action.startsWith('sort-')){
    const next=action.slice(5);
    desc=next===sort?!desc:next!=='name';
    sort=next;draw();return;
  }
  switch(action) {
    case 'theme':toggleTheme();break;
    case 'lang':
      if(uploading&&!confirm(t('Прервать загрузку и сменить язык?','Cancel upload and switch language?')))break;
      lang=t('en','ru');pref('lang',lang);document.documentElement.lang=lang;
      if(session.authenticated)openDrive();else loginPage();
      break;
    case 'reveal':{
      const input=$('#login input[name=password]');
      input.type=input.type==='password'?'text':'password';
      target.title=input.type==='text'?t('Скрыть пароль','Hide password'):t('Показать пароль','Show password');
      target.setAttribute('aria-label',target.title);
      target.innerHTML=icon(input.type==='text'?'hide':'eye');
      break;
    }
    case 'retry':void init();break;
    case 'profile':profile(target);break;
    case 'logout':void exit();break;
    case 'search':$('header').classList.add('searching');$('#query').focus();break;
    case 'clear':clearSearch();break;
    case 'grid':case 'list':view=action;pref('view',view);draw();break;
    case 'files':case 'favorites':case 'trash':case 'shares':navigate(action);break;
    case 'refresh':void load();void refreshStorage();break;
    case 'upload':if(!uploading)$('#upload').click();break;
    case 'cancel':closeDialog();break;
    case 'more':options(target);break;
    case 'parent':navigate('files',parent(directory));break;
    case 'ancestors':popup(target,directory.split('/').slice(0,-1).map((part,i)=>button('ancestor','files',part,'',false,`data-depth="${i+1}"`)).join(''));break;
    case 'ancestor':navigate('files',directory.split('/').slice(0,Number(target.dataset.depth)).join('/'));break;
    case 'open':if(current.folder)navigate('files',current.path);else void showFile(current);break;
    case 'location':navigate('files',parent(current.path));break;
    case 'download':download();break;
    case 'mkdir':case 'rename':actionDialog(action);break;
    case 'move':moveDialog();break;
    case 'favorite':void mutate('favorite',{path:current.path,enabled:!current.favorite});break;
    case 'remove':case 'purge':case 'revoke':confirmAction(action,current);break;
    case 'restore':void mutate('restore',{id:current.id},t('Восстановлено','Restored'));break;
    case 'versions':void versions();break;
    case 'share':if(session.canShare)shareDialog();break;
    case 'copy':linkDialog(current.url);break;
  }
});
document.addEventListener('keydown',e=>{
  if(menu.matches(':popover-open')){
    if(e.key==='Escape'){e.preventDefault();menu.hidePopover();anchor?.focus()}
    if(['ArrowUp','ArrowDown'].includes(e.key)){
      e.preventDefault();
      const buttons=[...menu.querySelectorAll('button,a')].filter(el=>el.offsetWidth>0);
      buttons[(buttons.indexOf(document.activeElement)+(e.key==='ArrowDown'?1:-1)+buttons.length)%buttons.length]?.focus();
    }
    return;
  }
  if(e.key==='/'&&!modal.open&&!e.ctrlKey&&!e.metaKey&&!e.altKey&&session.authenticated&&!e.target.closest('input,select')){
    e.preventDefault();$('header').classList.add('searching');$('#query').focus();
  }
});
window.addEventListener('resize',()=>menu.hidePopover());
window.addEventListener('hashchange',enter);
window.addEventListener('pageshow',e=>{if(e.persisted){reset();app.innerHTML=status();void init()}});
document.addEventListener('error',e=>{if(e.target instanceof HTMLImageElement&&e.target.closest('.visual'))e.target.remove()},true);
const colorMode=matchMedia('(prefers-color-scheme:dark)');
function followTheme(){
  document.documentElement.dataset.theme=['light','dark'].includes(pref('theme'))?pref('theme'):(colorMode.matches?'dark':'light');
}
colorMode.addEventListener('change',followTheme);
followTheme();
void init();
})();
