package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"path"
	"strings"
	"time"
)

type publicPickerItem struct {
	Name     string `json:"name"`
	Dir      bool   `json:"dir,omitempty"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
	Preview  bool   `json:"preview,omitempty"`
}

func renderPublicPicker(w http.ResponseWriter, r *http.Request, view publicLink, count int64, plan publicZipPlan, request publicArchiveRequest, revision string) {
	sum := sha256.Sum256([]byte(publicPickerJS))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// The folder data is inert JSON. Pin the one static script and prohibit
	// same-origin privileges, requests, form posts, third-party code and frames.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'; img-src data:; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; style-src 'unsafe-inline'; sandbox allow-downloads allow-scripts")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(20 * time.Second))
	root := plan.entries[0].file
	raw, _ := base64.RawURLEncoding.DecodeString(request.root) // validated by parseLinkChild
	rel := string(raw)
	if request.root == "" {
		request.root = "-"
	}
	url := "/d/" + view.Token
	zipURL := url + "/pick/" + request.root + "/" + revision + "/"
	view.pageStart(w, path.Base(root), false)
	fmt.Fprintf(w, `<style>%s</style><a class="arrow" href="%s">← Обычный список</a><section class="picker"><div class="lead">%s<div class="head"><h1><bdi>%s</bdi></h1><div class="meta">Объектов · %d &nbsp; %s</div></div><a class="action" download href="%s">%sСкачать всю папку</a></div><div class="note">`, publicPickerCSS, linkChildPath(view, rel, 0), publicFolderIcon, html.EscapeString(path.Base(root)), len(plan.entries)-1, linkPageSize(plan.total), linkFolderZip(view, rel), publicDownloadIcon)
	linkPageLimits(w, view, count)
	fmt.Fprint(w, `</div>`, publicPickerBody, `<script type="application/json" id="catalog">`)
	// Stream one row at a time so long HTML-escaped names never require a
	// second in-memory copy of the complete tree. Keep HTML escaping enabled.
	enc := json.NewEncoder(w)
	fmt.Fprint(w, `{"url":`)
	if enc.Encode(url) != nil {
		return
	}
	fmt.Fprint(w, `,"zip":`)
	if enc.Encode(zipURL) != nil {
		return
	}
	fmt.Fprint(w, `,"prefix":`)
	if enc.Encode(rel) != nil {
		return
	}
	fmt.Fprint(w, `,"items":[`)
	for i, entry := range plan.entries[1:] {
		if i != 0 {
			fmt.Fprint(w, ",")
		}
		item := publicPickerItem{
			Name: strings.TrimPrefix(entry.file, root+"/"), Dir: entry.dir, Modified: entry.modified,
		}
		if !entry.dir {
			item.Size, item.Preview = entry.size, view.inlineMedia(entry.file) != ""
		}
		if enc.Encode(item) != nil {
			return
		}
	}
	fmt.Fprint(w, `]}</script><script>`, publicPickerJS, `</script>`)
	publicPageEnd(w)
}

const publicPickerBody = `
<noscript><div class="empty">Для выбора файлов включите JavaScript или вернитесь к обычному списку.</div></noscript>
<div id="browser" hidden>
<div class="filters">
<input id="search" aria-label="Поиск по всей папке" type="search" placeholder="Поиск по всей папке" maxlength="255" autocomplete="off">
<select id="order" aria-label="Сортировка"><option value="name">По имени</option><option value="size">По размеру</option><option value="modified">По дате</option></select>
<button id="direction" aria-label="Изменить порядок" title="По возрастанию">↑</button>
</div>
<div class="selection">
<div><strong id="summary" aria-live="polite"></strong><small id="scope"></small></div>
<button id="clear" hidden>Снять выбор</button>
<a class="primary" id="download" download hidden>Скачать выбранное ZIP</a>
</div>
<div class="current"><button id="up" hidden>← Назад</button><bdi id="location"></bdi><button id="all">Выбрать всё</button></div>
<div id="rows"></div>
<nav id="pages" aria-label="Страницы" hidden><button id="prev">← Назад</button><small id="page"></small><button id="next">Далее →</button></nav>
</div>
`

const publicPickerCSS = `
[hidden]{display:none!important}.picker{overflow:visible}.picker input,.picker button,.picker select{font:inherit;color:inherit;min-width:0;background:var(--paper);border:1px solid var(--line);border-radius:8px;min-height:40px;padding:8px 11px}
.picker button{color:var(--action);cursor:pointer;font-size:14px}.picker button:disabled{opacity:.55;cursor:default}
.picker button:hover{background:var(--hover)}.picker :focus-visible{outline:2px solid var(--action);outline-offset:2px}
.filters,.selection,.current{display:flex;flex-wrap:wrap;align-items:center;gap:10px;padding:12px 28px}.filters input{flex:1}
.filters{padding-top:0}.filters #direction{width:42px;font-size:18px;padding:5px}.current bdi{flex:1;min-width:50px}
.selection{position:sticky;top:0;z-index:1;background:var(--hover);border-block:1px solid var(--line)}.selection>div{flex:1;min-width:122px}
.selection small{display:block}.selection .primary{font-size:14px}.current button,.selection button{padding:5px 8px;background:transparent;border:0}
.picker .entry{display:grid;grid-template-columns:24px minmax(0,1fr) auto;gap:12px}.picker .entry:last-child{border-radius:0 0 18px 18px}
.picker .entry input{width:20px;height:20px;min-height:20px;margin:0;cursor:pointer;accent-color:#006fbb}
.picker .entry:has(:checked){background:var(--hover)}
.picker .entry button{border:0;background:transparent;text-align:left;padding:0;display:block;font-weight:600;overflow-wrap:anywhere}
.picker .entry a:not(.action){font-weight:550}.picker .entry small{display:block;padding:2px 0}
.picker .entry>div{padding-block:10px}.picker .entry .tools{min-width:0}
@media(max-width:620px){.filters,.selection,.current{padding:10px 14px;gap:6px}.filters input{flex:1 1 100%;font-size:16px}.filters select{flex:1}
.picker .entry{grid-template-columns:20px minmax(0,1fr) auto;gap:9px;font-size:14px}.picker .entry .tools{max-width:78px;font-size:12px}
.picker .entry .action{font-size:12px;padding:8px}.picker .entry small{font-size:12px}.selection small{font-size:11px}.selection strong{font-size:13px}.selection .primary{padding:12px}.picker nav button{padding:6px;font-size:13px}}
`

const publicPickerJS = `
(()=> {
'use strict';
const byId=id=>document.getElementById(id);
const catalog=byId('catalog'), data=JSON.parse(catalog.textContent), items=data.items;
catalog.remove();
const make=(tag,label,style)=>{
 const el=document.createElement(tag);el.textContent=label;if(style)el.className=style;return el;
};
const ui={};
for(const el of document.querySelectorAll('#browser [id]'))ui[el.id]=el;
const parent=name=>name.slice(0,Math.max(0,name.lastIndexOf('/')));
const index=new Map(), limit=64;
const textOrder=new Intl.Collator('ru',{numeric:true,sensitivity:'base'});
const date=new Intl.DateTimeFormat('ru',{dateStyle:'short',timeStyle:'short'});
const fmt=new Intl.NumberFormat('ru',{maximumFractionDigits:1});
function bytes(size){
 let i=0;while(size>=1024&&i<5){size/=1024;i++;}
 return fmt.format(size)+' '+['Б','КиБ','МиБ','ГиБ','ТиБ','ПиБ'][i];
}
items.forEach((v,n)=>{
 v.id=n+1; v.folded=v.name.toLowerCase(); v.base=parent(v.name); v.title=v.name.slice(v.name.lastIndexOf('/')+1);
 if(v.dir)v.size=0;
 index.set(v.name,v);
});
for(let n=items.length-1;n>=0;n--){
 const v=items[n];if(v.base)index.get(v.base).size+=v.size;
}
let folder='', page=0, sort=1, visible=[], timer;
const selected=new Set();
function update(){
 const bitmap=new Uint8Array(Math.ceil((items.length+1)/8));
 let size=0,count=0;
 for(const v of items){
  v.covered=v.base!=='' && index.get(v.base).included;
  if(v.covered)selected.delete(v.id);
  v.included=v.covered||selected.has(v.id);
  if(!v.included)continue;
  if(!v.dir){size+=v.size;count++;}
  if(!v.covered)bitmap[v.id>>3]|=1<<(v.id%8);
 }
 for(const check of ui.rows.querySelectorAll('input')){
  const v=items[Number(check.value)-1];
  check.checked=v.included;check.disabled=v.covered;
  check.title=v.covered?'Выбрана родительская папка':'';
 }
 ui.summary.textContent=selected.size?'Выбрано · '+selected.size+' / '+bytes(size):'Выберите файлы или папки';
 ui.scope.textContent=selected.size?'Файлов в архиве · '+count:'Папки включают всё содержимое';
 ui.clear.hidden=ui.download.hidden=!selected.size;
 if(selected.size)ui.download.href=data.zip+Array.from(bitmap,n=>n.toString(16).padStart(2,'0')).join('');
 else ui.download.removeAttribute('href');
 ui.all.disabled=!!timer||!visible.some(v=>!v.included);
}
function openFolder(name){
 folder=name;ui.search.value='';filter();
}
function row(v,search){
 const line=make('div','','entry'), check=make('input','');
 check.type='checkbox';check.value=v.id;check.setAttribute('aria-label','Выбрать '+v.name);
 check.onchange=()=>{if(check.checked)selected.add(v.id);else selected.delete(v.id);update();};
 const main=make('div',''), actions=make('div','','tools'), name=make(v.dir?'button':'a','');
 const rel=(data.prefix?data.prefix+'/':'')+v.name;
 const enc=btoa(String.fromCharCode(...new TextEncoder().encode(rel))).replace(/\+/g,'-').replace(/\//g,'_').replace(/=+$/,'');
 const href=data.url+(v.dir?'/zip/':'/0/')+enc;
 if(v.dir)name.onclick=()=>openFolder(v.name);
 else {name.href=href;name.download='';}
 name.append(make('bdi',search?v.name:v.title));
 const d=new Date(v.modified*1000);
 main.append(name,make('small',(v.dir?'Папка · ':'')+bytes(v.size)+(isNaN(d.getTime())?'':' · '+date.format(d))));
 if(v.preview){
  const preview=make('a','Просмотр');preview.rel='noreferrer';preview.href=data.url+'/preview/0/'+enc;
  actions.append(preview);
 }
 const download=make('a',v.dir?'ZIP':'Скачать','action');
 download.href=href;download.download='';download.setAttribute('aria-label','Скачать '+v.name);
 actions.append(download);line.append(check,main,actions);return line;
}
function draw(){
 const search=ui.search.value.trim()!=='';
 ui.rows.replaceChildren(...visible.slice(page*limit,(page+1)*limit).map(v=>row(v,search)));
 if(!visible.length)ui.rows.append(make('div',search?'Ничего не найдено':'Папка пуста','empty'));
 ui.up.hidden=!folder&&!search;
 ui.location.textContent=search?'Найдено · '+visible.length:folder||'Вся папка';
 ui.pages.hidden=visible.length<=limit;ui.prev.disabled=!page;ui.next.disabled=(page+1)*limit>=visible.length;
 ui.page.textContent=(page+1)+' / '+Math.max(1,Math.ceil(visible.length/limit));update();
}
function filter(){
 clearTimeout(timer);timer=undefined;
 const q=ui.search.value.trim().toLowerCase(), k=ui.order.value;
 visible=items.filter(v=>q?v.folded.includes(q):v.base===folder);
 visible.sort((a,b)=>sort*((k==='name'?0:a[k]-b[k])||textOrder.compare(a.title,b.title)));
 page=0;draw();
}
ui.search.oninput=()=>{clearTimeout(timer);ui.all.disabled=true;timer=setTimeout(filter,120);};
ui.order.onchange=filter;
ui.direction.onclick=()=>{
 sort=-sort;ui.direction.textContent=sort===1?'↑':'↓';ui.direction.title=sort===1?'По возрастанию':'По убыванию';filter();
};
ui.up.onclick=()=>openFolder(ui.search.value.trim()?folder:parent(folder));
ui.clear.onclick=()=>{selected.clear();update();};
ui.all.onclick=()=>{if(timer)return;for(const v of visible)selected.add(v.id);update();};
function turn(n){page+=n;draw();ui.location.scrollIntoView({block:'center'});}
ui.prev.onclick=()=>turn(-1);ui.next.onclick=()=>turn(1);
filter();byId('browser').hidden=false;
})();
`
