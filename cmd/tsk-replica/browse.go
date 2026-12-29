package main

import (
	"fmt"
	"net/http"
)

// Sort and search only this authenticated listing, without logging queries,
// elevating sandbox privileges, or adding any dependency on the owner UI.
func browsePolicy(w http.ResponseWriter) string {
	nonce := newGeneration()
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; style-src 'unsafe-inline'; frame-ancestors 'none'; sandbox allow-downloads allow-scripts")
	return nonce
}
func browseTools(w http.ResponseWriter) {
	fmt.Fprint(w, `<style>nav{display:flex;flex-wrap:wrap;gap:.65rem;align-items:center;margin-block:1.25rem}nav input,nav select{border:1px solid #879aaa99;border-radius:.5rem;padding:.7rem;font:inherit;color:inherit;background:Canvas;min-width:0}nav input{flex:1 1 13rem}nav select{max-width:100%}output{font-size:.875rem;opacity:.85}main a[hidden]{display:none}main a{display:flex;align-items:center;justify-content:space-between;gap:.5rem;text-decoration:none}main a:hover bdi{text-decoration:underline}main small{flex-shrink:0}</style><nav hidden style="display:none"><input type="search" aria-label="Поиск" placeholder="Поиск по названию"><select aria-label="Сортировка"><option value="az">По имени А–Я</option><option value="za">По имени Я–А</option><option value="big">Сначала большие</option><option value="small">Сначала маленькие</option></select><output aria-live="polite"></output></nav><main>`)
}
func finishBrowse(w http.ResponseWriter, nonce string) {
	fmt.Fprintf(w, `</main><script nonce="%s">(()=>{const root=document.querySelector('main'),nav=document.querySelector('nav'),input=nav.querySelector('input'),order=nav.querySelector('select'),out=nav.querySelector('output'),items=Array.from(root.querySelectorAll('a'),e=>({e,name:e.querySelector('bdi').textContent.toLocaleLowerCase(),size:parseInt(e.querySelector('small').textContent,10)}));if(!items.length)return;const collator=new Intl.Collator('ru',{numeric:true});function search(){let n=0;const q=input.value.trim().toLocaleLowerCase();for(const x of items){x.e.hidden=!x.name.includes(q);if(!x.e.hidden)n++}out.textContent=n?n+' / '+items.length:'Нет совпадений'}function sort(){const k=order.value;items.sort((a,b)=>(k==='big'?b.size-a.size:k==='small'?a.size-b.size:0)||(k==='za'?-1:1)*collator.compare(a.name,b.name));const frag=document.createDocumentFragment();for(const x of items)frag.append(x.e);root.append(frag)}input.oninput=search;order.onchange=sort;nav.hidden=false;nav.removeAttribute('style');sort();search()})();</script></html>`, nonce)
}
