"use strict";
const $=i=>document.getElementById(i);
const TOKEN=new URLSearchParams(location.search).get("t")||"";
const esc=s=>String(s??"").replace(/[&<>"']/g,c=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c]));
let S=null,L=new Map(),tab="speak",follow=true,sumData=null,aiBusy="";
async function run(cmd,extra){
  let r;
  try{r=await(await fetch("/cmd",{method:"POST",headers:{"X-Token":TOKEN,"Content-Type":"application/json"},body:JSON.stringify({cmd,...extra})})).json()}
  catch{throw new Error("程序已经关掉了，请重新打开会议助手")}
  if(!r.ok)throw new Error(r.error||"没有成功");
  return r.value;
}
const go=(cmd,extra)=>run(cmd,extra).catch(e=>toast(e.message));
let tT;function toast(t){const e=$("toast");e.textContent=t;e.className="on";clearTimeout(tT);tT=setTimeout(()=>e.className="",Math.min(9000,2500+t.length*90))}
const model=k=>S?.models.find(m=>m.key===k)||{};
const gb=n=>n>9e8?(n/1e9).toFixed(1)+" GB":Math.round(n/1e6)+" MB";
async function copy(t){try{await navigator.clipboard.writeText(t);toast("已复制")}catch{toast("复制不了，请手动选中")}}

// ---- tabs ----
const TABS=[["cap","字幕"],["speak","帮我开口"],["sum","会议分析"],["notes","我的资料"],["prac","面试提示"],["set","设置"]];
$("tabs").innerHTML=TABS.map(([k,n])=>`<button data-tab="${k}" class="${k==="cap"?"only":""}">${n}</button>`).join("");
function show(k){
  tab=k;document.querySelector("main").className=k==="cap"?"cap":"";
  for(const b of $("tabs").children)b.classList.toggle("on",b.dataset.tab===k||(k==="cap"&&b.dataset.tab==="cap"));
  if(k!=="cap")for(const [t] of TABS)if(t!=="cap")$("p-"+t).hidden=t!==k;
  if(k==="notes"&&!notesLoaded)loadNotes();
  if(k==="set")drawSet(true);
  if(k==="prac")drawPrac();
}
$("tabs").onclick=e=>{const b=e.target.closest("[data-tab]");if(b)show(b.dataset.tab)};

// ---- top bar ----
function setMode(m){if(!S||S.settings.mode===m)return;save({mode:m});if(S.listening)go("start",{text:m})}
$("mCall").onclick=()=>setMode("call");$("mRoom").onclick=()=>setMode("room");
$("go").onclick=()=>{if(S.listening)go("stop");else go("start",{text:S.settings.mode})};
$("clear").onclick=()=>{if(confirm("清空屏幕上的字幕和分析？没存的内容找不回来。"))go("clear")};
$("save").onclick=()=>{
  const p=n=>String(n).padStart(2,"0"),d=new Date();
  let t=`会议记录 ${d.getFullYear()}-${p(d.getMonth()+1)}-${p(d.getDate())}\n机器听写，可能有错。\n\n`;
  for(const l of sorted())if(l.final)t+=`[${clock(l.at)}] ${l.who==="me"?"我":"对方"}${l.sure?"":"（不确定）"}：${l.text}\n${l.zh?"    "+l.zh+"\n":""}`;
  if(sumData)t+="\n分析\n"+SUM.filter(([k])=>sumData[k]?.length).map(([k,n])=>n+"\n"+sumData[k].map(x=>"- "+x).join("\n")).join("\n\n")+"\n";
  const a=document.createElement("a");a.href=URL.createObjectURL(new Blob(["\ufeff"+t.replace(/\n/g,"\r\n")],{type:"text/plain"}));
  a.download=`会议记录_${d.getFullYear()}${p(d.getMonth()+1)}${p(d.getDate())}_${p(d.getHours())}${p(d.getMinutes())}.txt`;a.click();setTimeout(()=>URL.revokeObjectURL(a.href),5000);
};
const clock=t=>new Date(t).toLocaleTimeString("zh-CN",{hour:"2-digit",minute:"2-digit",hour12:false});
const save=p=>go("settings",{settings:{...S.settings,...p}});

function drawTop(){
  const m=S.settings.mode;
  $("mCall").classList.toggle("on",m==="call");$("mRoom").classList.toggle("on",m==="room");
  $("mCall").setAttribute("aria-checked",m==="call");$("mRoom").setAttribute("aria-checked",m==="room");
  const g=$("go");g.disabled=!S.listening&&(S.asr!=="ready"||S.enrolling);g.classList.toggle("on",S.listening);
  g.textContent=S.listening?"停止":S.asr==="loading"?"正在准备…":"开始听";
  $("meters").hidden=!S.listening;$("pcM").hidden=S.mode!=="call";
  if(!S.listening)$("gap").textContent="";
  document.documentElement.style.setProperty("--fs",(S.settings.font||18)+"px");
}
const bar=v=>Math.min(100,Math.max(0,(Math.log10(v+1e-5)+3.3)*42))+"%";
function level(e){
  $("lvMic").style.width=bar(e.mic);$("lvPc").style.width=bar(e.pc);
  $("gap").textContent=!e.heard?"":e.pcTalk||e.micTalk?"":e.quiet>1100?"现在安静，可以开口":"";
}

// ---- captions ----
const sorted=()=>[...L.values()].sort((a,b)=>a.at-b.at||a.id-b.id);
function lineEl(l){
  let e=document.getElementById("l"+l.id);
  if(!e){e=document.createElement("div");e.id="l"+l.id;}
  e.dataset.at=l.at;
  e.className="ln "+l.who+(l.final?"":" part")+(l.q>=2?" q":"");
  const who=l.who==="me"?"我":"对方";
  e.innerHTML=`<button class="who" data-flip="${l.id}" title="认错了就点一下改过来${l.score?`（像你的程度 ${l.score.toFixed(2)}）`:""}">${who}${l.final&&!l.sure?"？":""}</button><div><div class="en" lang="en">${esc(l.text)}</div>${l.zh?`<div class="zh">${esc(l.zh)}</div>`:l.final&&l.who==="other"&&S?.settings.translate&&model("mt").ready?'<div class="zh">…</div>':""}</div>`;
  return e;
}
function place(l){
  const box=$("lines"),e=lineEl(l);let at=null;
  for(let n=box.lastElementChild;n;n=n.previousElementSibling){if(n===e)continue;if(+n.dataset.at<=l.at){break}at=n}
  if(!e.parentNode||e.nextElementSibling!==at)box.insertBefore(e,at);
  if(follow)box.scrollTop=box.scrollHeight;
}
$("lines").onscroll=()=>{const b=$("lines");follow=b.scrollHeight-b.scrollTop-b.clientHeight<80;$("down").hidden=follow};
$("down").onclick=()=>{follow=true;$("lines").scrollTop=1e9};
$("lines").onclick=e=>{const b=e.target.closest("[data-flip]");if(b){const l=L.get(+b.dataset.flip);if(l)go("relabel",{id:l.id,text:l.who==="me"?"other":"me"})}};
function onLine(l){
  const old=L.get(l.id);L.set(l.id,l);place(l);
  if(l.final&&l.who==="other"&&l.q>=2&&(!old?.final||old.who!=="other"))showAsk(l);
  else if(askId===l.id)showAsk(l);
  pracLine(l,l.final&&(!old||!old.final||old.who!==l.who));
  $("save").hidden=$("clear").hidden=false;
}
let askId=0;
function showAsk(l){
  if(prac.on)return;
  if(l.who!=="other"){if(askId===l.id)$("ask").hidden=true;return}
  askId=l.id;const a=$("ask");a.hidden=false;
  a.innerHTML=`<h3><span>${l.q===3?"叫到你的名字了":"可能在问你"}</span><button class="quiet" data-x>知道了</button></h3><div class="en" lang="en">${esc(l.text)}</div><div class="zh">${esc(l.zh||"")}</div>`+
   (l.cards?.length?`<div class="facts">${l.cards.map(c=>`<b>${esc(c.title)}</b><ul>${c.facts.map(f=>`<li>${esc(f)}</li>`).join("")}</ul>`).join("")}</div>`:"")+
   `<div class="row"><button data-say="Good question, let me think for a second.">先想一下</button><button data-say="Sorry, could you say that again?">请再说一遍</button></div>`;
}
$("ask").onclick=e=>{if(e.target.closest("[data-x]"))$("ask").hidden=true;const s=e.target.closest("[data-say]");if(s){const p=PHRASES.flatMap(x=>x[1]).find(x=>x[0]===s.dataset.say);say(p[0],p[1]);if(tab!=="speak")show("speak")}};

// ---- first steps ----
function dl(k,label){const m=model(k);
  return m.ready?`<p>已下载</p>`:m.busy?`<div class="bar"><b style="width:${(100*m.done/m.total).toFixed(1)}%"></b></div><p>${gb(m.done)} / ${gb(m.total)} <button class="quiet" data-pause="${k}">暂停</button></p>`:
  `<button class="${k==="chat"?"":"main"}" data-dl="${k}">${label||"下载"}（${gb(m.total)}）</button>${m.error?`<p class="err">${esc(m.error)}</p>`:""}`}
function drawSetup(){
  const box=$("setup"),need=S.asr!=="ready"||!S.voice||S.enrolling;
  const showIt=need&&!S.listening&&L.size===0;
  box.hidden=!showIt;$("lines").hidden=showIt;if(!showIt)return;
  if(S.enrolling)return drawEnroll(box);
  const a=model("asr"),st=S.asr==="loading"?"<p>已下载，正在打开…</p>":dl("asr");
  const bad=a.ready&&!["ready","loading","none"].includes(S.asr),st2=bad?`<p class="err">${S.asr==="crashed"?"上次打开语音识别时程序突然关掉了。":esc(S.asr)+"。"}先再试一次，还不行就重新下载。</p><div class="row"><button class="main" data-reload>再试一次</button><button data-redl>重新下载</button></div>`:st;
  const h=`<h2>第一次用，三步</h2>
  <div class="step ${a.ready&&!bad?"ok":""}"><i>1</i><div><h3>下载语音识别</h3><p>只下载一次，之后不联网也能用。你们说的话只在这台电脑上处理。</p>${st2}</div></div>
  <div class="step ${model("mt").ready?"ok":""}"><i>2</i><div><h3>下载中英翻译</h3><p>对方的话自动出中文，你打的中文想法变成英文。</p>${dl("mt")}</div></div>
  <div class="step ${S.voice?"ok":""}"><i>3</i><div><h3>录一段你的声音</h3><p>读一段文字，大约 40 秒，程序就能认出哪句是你说的。录音用完就丢，只留一组数字。</p>${S.voice?"<p>已录好</p>":'<button class="main" data-enroll>开始录</button>'}</div></div>
  ${S.asr==="ready"&&!S.voice?'<p class="note">线上会议不录也能用，因为麦克风里是你，电脑声音里是别人。面对面共用一个麦克风时一定要录。</p>':""}`;
  if(box.dataset.h!==h){box.innerHTML=h;box.dataset.h=h}
}
let enSecs=0;
function drawEnroll(box){box.dataset.h="";box.innerHTML=`<h2>用平时开会的声音读这段</h2><p>请让别人先别说话。用你开会时用的那个麦克风。</p><div class="read">${esc(READ)}</div><div class="bar"><b id="enBar"></b></div><p id="enTxt">还没听到声音</p><div class="row"><button class="main" data-endone disabled>读完了</button><button data-encancel>取消</button></div>`;enSecs=0}
function enroll(e){enSecs=e.secs;const b=$("enBar");if(!b)return;b.style.width=Math.min(100,e.secs/25*100)+"%";$("enTxt").textContent=e.secs<1?(e.mic<0.002?"还没听到声音，看看麦克风是不是静音":"听到一点声音了，开始读吧"):`听到你说话 ${Math.floor(e.secs)} 秒`+(e.secs<12?"，再读一会儿":e.secs<25?"，够用了，读完更准":"，可以了");document.querySelector("[data-endone]").disabled=e.secs<12}
document.addEventListener("click",e=>{
  const t=e.target.closest("button");if(!t)return;const d=t.dataset;
  if(d.dl)go("download",{key:d.dl});
  if(d.pause)go("pause",{key:d.pause});
  if("enroll" in d){L.size&&!S.listening&&$("lines").childElementCount?confirm("录声音前要先清空屏幕上的字幕，可以吗？")&&go("clear").then(()=>go("enrollStart")):go("enrollStart");show(innerWidth>860?tab:"cap")}
  if("reload" in d)go("loadASR");
  if("redl" in d)go("deleteModel",{key:"asr"}).then(()=>go("download",{key:"asr"}));
  if("endone" in d){t.disabled=true;run("enrollStop",{keep:true}).then(()=>toast("录好了，以后能认出你了")).catch(x=>toast(x.message))}
  if("encancel" in d)go("enrollStop",{keep:false});
  if(d.copy)copy(d.copy);
});

// ---- help me speak ----
$("p-speak").innerHTML=`<h2>打中文，变英文</h2>
<textarea id="zhIn" placeholder="例如：排水那部分我还想再核对一下，周五前给结果"></textarea>
<div class="row" style="margin-top:8px"><button id="zhGo" class="main">变成英文</button><button id="zhPol">给两种更口语的说法</button></div>
<div id="sayBox"></div>
<h2>想不到说什么</h2><p class="note">根据别人刚说的内容，给两个你可以问他们的问题。</p><button id="qGo">我可以问什么？</button><div id="qBox"></div>
<h2>现成的短句</h2><p class="note">点一句，放大显示在上面。</p>${PHRASES.map(([n,a])=>`<h3 style="font-size:14px;margin:10px 0 0">${n}</h3><div class="ph">${a.map(([en,zh])=>`<button data-en="${esc(en)}" data-zh="${esc(zh)}"><b lang="en" style="font-weight:500">${esc(en)}</b><span>${esc(zh)}</span></button>`).join("")}</div>`).join("")}`;
function say(en,zh){$("sayBox").innerHTML=`<div class="say"><div class="big" lang="en">${esc(en)}</div>${zh?`<div class="sm">${esc(zh)}</div>`:""}<button class="quiet" data-copy="${esc(en)}">复制</button></div>`;$("side").scrollTo({top:0})}
const pairs=(a,box)=>{box.innerHTML=(a||[]).map(p=>`<div class="say"><div class="big" lang="en">${esc(p.en)}</div><div class="sm">${esc(p.zh)}</div><button class="quiet" data-copy="${esc(p.en)}">复制</button></div>`).join("")};
async function busy(btn,box,f){btn.disabled=true;box.innerHTML='<p class="note">正在想…第一次要多等一会儿，模型要先打开。</p>';try{await f()}catch(e){box.innerHTML=`<p class="err">${esc(e.message)}</p>`}btn.disabled=false}
$("zhGo").onclick=()=>{const t=$("zhIn").value.trim();if(t)busy($("zhGo"),$("sayBox"),async()=>say(await run("zh2en",{text:t}),t))};
$("zhPol").onclick=()=>{const t=$("zhIn").value.trim();if(t)busy($("zhPol"),$("sayBox"),async()=>pairs(await run("polish",{text:t}),$("sayBox")))};
$("zhIn").onkeydown=e=>{if(e.key==="Enter"&&!e.shiftKey&&!e.isComposing){e.preventDefault();$("zhGo").click()}};
$("qGo").onclick=()=>busy($("qGo"),$("qBox"),async()=>pairs(await run("questions"),$("qBox")));
$("p-speak").addEventListener("click",e=>{const b=e.target.closest("[data-en]");if(b)say(b.dataset.en,b.dataset.zh)});

// ---- analysis ----
const SUM=[["to_me","问到你的"],["my_todo","你要做的"],["decisions","已经决定的"],["points","讨论要点"],["others_todo","别人要做的"],["open","还没定的"]];
$("p-sum").innerHTML=`<div class="row"><button id="sumGo" class="main">现在分析</button><label class="row"><input type="checkbox" id="sumAuto"> 开会时每 3 分钟自动更新</label></div><p id="sumNote" class="note" style="margin-top:8px"></p><div id="sumBox"></div>`;
$("sumGo").onclick=()=>go("analyse");$("sumAuto").onchange=e=>save({auto:e.target.checked});
function drawSum(){
  const m=model("chat");$("sumGo").disabled=!m.ready||aiBusy==="analysis";$("sumAuto").checked=S.settings.auto;
  $("sumNote").innerHTML=!m.ready?`这个功能要另外下载一个模型，也在你电脑上跑。${S.ram<12000?"你的内存不到 12 GB，可能会很慢。":""}<br>`+dl("chat"):aiBusy==="analysis"?"正在分析，字幕不受影响…":sumData?`${sumData.at} 更新。机器整理的，重要的事请对照字幕核对。`:"会议进行一会儿以后点上面的按钮。";
  $("sumBox").innerHTML=!sumData?"":SUM.filter(([k])=>sumData[k]?.length).map(([k,n])=>`<h2>${n}</h2><ul>${sumData[k].map(x=>`<li>${esc(x)}</li>`).join("")}</ul>`).join("")||"<p>这段内容里没有要点。</p>";
}

// ---- my notes ----
let notesLoaded=false;
$("p-notes").innerHTML=`<p>别人问到你自己时，这里的内容会以要点提示你。只存在这台电脑上。</p>
<textarea id="nt" spellcheck="false" style="min-height:44vh;font-size:14px;line-height:1.6"></textarea>
<div class="row" style="margin-top:8px"><button id="ntSave" class="main">保存</button><button id="ntLoad">从文件导入</button><input type="file" id="ntFile" accept=".md,.txt" hidden></div>
<h2>试一下</h2><input type="text" id="ntTry" placeholder="打一句别人可能会问的英文，按回车"><div id="ntOut"></div>`;
async function loadNotes(){try{$("nt").value=await run("notes");notesLoaded=true}catch(e){toast(e.message)}}
const saveNotes=()=>run("saveNotes",{text:$("nt").value}).then(n=>toast(`存好了，一共 ${n} 个话题`)).catch(e=>toast(e.message));
$("ntSave").onclick=saveNotes;$("ntLoad").onclick=()=>$("ntFile").click();
$("ntFile").onchange=async e=>{const f=e.target.files[0];if(!f)return;$("nt").value=await f.text();e.target.value="";notesLoaded=true;await saveNotes()};
$("ntTry").onkeydown=async e=>{if(e.key!=="Enter")return;const c=await run("lookup",{text:e.target.value}).catch(x=>toast(x.message));$("ntOut").innerHTML=c?.length?c.map(x=>`<h2>${esc(x.title)}</h2><ul>${x.facts.map(f=>`<li>${esc(f)}</li>`).join("")}</ul>`).join(""):"<p class=note style='margin-top:8px'>没找到相关的。可以把问题里的词加到那个话题的“关键词”里，再点保存。</p>"};

// ---- interview rehearsal (face to face only) ----
let bank=null;const prac={on:false,cur:null,hide:false,open:false,answer:new Map,from:0,t0:0,ms:0,done:null,usePts:true,useLLM:false,llm:null,llmBusy:false,llmErr:""};let pT;
async function loadBank(){bank=await run("bank");bank.questions.forEach((q,i)=>{q.id=q.id||"q"+i;q.kw=q.kw||q.q.toLowerCase().match(/[a-z]{4,}/g)?.map(w=>[w,1.5])||[];q.rx=q.kw.map(([p,w])=>[new RegExp("(^|[^a-z0-9])"+p.replace(/[.*+?^${}()|[\]\\]/g,"\\$&")+"($|[^a-z0-9])","i"),w])})}
const score=t=>bank.questions.map(q=>({q,s:q.rx.reduce((a,[r,w])=>a+(r.test(t)?w:0),0)})).filter(o=>o.s>=3).sort((a,b)=>b.s-a.s);
function pick(q){prac.cur=q;prac.open=false;prac.answer=new Map;prac.from=Date.now()-1500;prac.ms=0;prac.t0=0;prac.done=null;prac.llm=null;prac.llmErr="";drawPrac();maybeCue()}
async function maybeCue(){
  if(!prac.useLLM||!prac.cur||prac.llm||prac.llmBusy)return;
  if(!model("chat").ready){prac.llmErr="LLM 提示要先在设置里下载“会议分析”模型。";drawPrac();return}
  prac.llmBusy=true;const q=prac.cur;drawPrac();
  try{const cues=await run("cue",{question:q.q,points:(q.pts||[]).join("\n")});if(prac.cur===q)prac.llm=cues}
  catch(e){if(prac.cur===q)prac.llmErr=e.message}
  prac.llmBusy=false;drawPrac();
}
const modeHtml=()=>`<div class="row" style="gap:16px;margin:8px 0"><label class="row note"><input type="checkbox" id="prUsePts" ${prac.usePts?"checked":""}> 我准备的要点</label><label class="row note"><input type="checkbox" id="prUseLLM" ${prac.useLLM?"checked":""}> LLM 实时提示</label></div>`;
function modeBind(){const a=$("prUsePts"),b=$("prUseLLM");if(a)a.onchange=e=>{prac.usePts=e.target.checked;drawPrac()};if(b)b.onchange=e=>{prac.useLLM=e.target.checked;if(prac.useLLM)maybeCue();drawPrac()}}
const said=()=>[...prac.answer.values()].join(" ");
function pracLine(l,fresh){
  if(!prac.on||!bank)return;
  if(l.who==="other"){prac.answer.delete(l.id);if(fresh){const m=score(l.text);
    if(m.length&&m[0].q!==prac.cur){pick(m[0].q);prac.from=l.at}
    else if(!m.length&&prac.useLLM&&/\?\s*$/.test(l.text.trim())&&l.text.trim().split(/\s+/).length>=4){pick({id:"live",q:l.text.trim(),zh:"现场题目",pts:[]});prac.from=l.at}
  }return}
  if(!prac.cur||prac.done||l.at<prac.from)return;
  if(!prac.t0&&!prac.ms){prac.t0=Math.min(Date.now(),l.at);tick()}
  prac.answer.set(l.id,l.text);const e=$("prAns");if(e)e.textContent=said();
}
const pTime=()=>prac.ms+(prac.t0?Date.now()-prac.t0:0);
function tick(){clearInterval(pT);pT=setInterval(()=>{const e=$("prClk");if(!e||!prac.t0)return;const s=Math.floor(pTime()/1000);e.textContent=Math.floor(s/60)+":"+String(s%60).padStart(2,"0");e.className="clock"+(s>=120?" l":s>=90?" w":"")},250)}
const FILL=["um","uh","like","you know","basically","actually","kind of","sort of","i mean"];
function measure(){
  const t=said(),w=t.toLowerCase().match(/[a-z0-9']+/g)||[],mn=pTime()/60000,low=" "+w.join(" ")+" ";
  const fill=FILL.map(f=>[f,low.split(" "+f+" ").length-1]).filter(x=>x[1]>0);
  const st=x=>x.replace(/(ing|ed|es|s)$/,"");const have=new Set(w.map(st));
  const pts=(prac.cur.pts||[]).map(p=>{const k=[...new Set((p.toLowerCase().match(/[a-z0-9.]{4,}/g)||[]).map(st))];return{p,ok:k.length>0&&k.filter(x=>have.has(x)).length/k.length>=.34}});
  return{words:w.length,wpm:mn>.1?Math.round(w.length/mn):0,fill,pts,text:t}
}
async function drawPrac(){
  const p=$("p-prac");
  if(!bank)try{await loadBank()}catch(e){p.innerHTML=`<p class=err>${esc(e.message)}</p>`;return}
  if(S.settings.mode==="room"&&!S.voice){p.innerHTML=`<h2>面试提示</h2><p>面对面时要先录一段你的声音，程序才能分清谁在读题、谁在回答。线上会议不用录，靠麦克风和电脑声音分开。</p><button class="main" data-enroll>开始录</button>`;return}
  if(!prac.on||!S.listening){p.innerHTML=`<h2>面试提示</h2><p>对方用英文问一道题，程序找到它、给你提示并计时。面对面和线上会议都能用。也可以一个人练，让电脑念题。</p>${modeHtml()}<p class="note">两种提示可以只开一种，也可以都开。正式面试要用，先告诉面试官。</p><div class="row"><button class="main" id="prOn" ${S.asr!=="ready"?"disabled":""}>开始</button></div>${bankHtml()}`;
    $("prOn").onclick=async()=>{prac.on=true;prac.cur=null;$("ask").hidden=true;if(!S.listening)await go("start",{text:S.settings.mode});drawPrac()};modeBind();bankBind();return}
  const q=prac.cur;
  if(!q){p.innerHTML=`<h2>等题目</h2><p>请对方用英文问一道题，或者：</p>${modeHtml()}<div class="row"><button class="main" id="prRand">随机出一题</button><button id="prEnd">结束</button></div>${bankHtml()}`;$("prRand").onclick=()=>pick(rand());$("prEnd").onclick=()=>{prac.on=false;drawPrac()};modeBind();bankBind();return}
  const d=prac.done,shut=prac.hide&&!prac.open&&!d;
  p.innerHTML=`<p class="note">${esc(q.group||"")} ${esc(q.zh||"")}</p><h2 style="font-size:20px;margin:0 0 8px" lang="en">${esc(q.q)}</h2>
  <div class="row"><button id="prRead">念出题目</button><label class="row note"><input type="checkbox" id="prHide" ${prac.hide?"checked":""}> 先遮住提示</label></div>${modeHtml()}
  ${d?"":`<div class="row" style="margin:12px 0"><div id="prClk" class="clock">0:00</div><button class="main" id="prDone">答完了</button></div><p class="note">你开口后自动计时。1 分半变绿，2 分钟变红。</p>`}
  ${d?fbHtml(d):shut?`<button id="prShow">显示提示</button>`:`
    ${prac.usePts?`${q.story?`<p><b>用这个：</b>${esc(q.story)}</p>`:""}<ul>${(q.pts||[]).map(x=>`<li>${esc(x)}</li>`).join("")}</ul>${q.guess?`<p style="background:var(--hotbg);padding:8px;border-radius:8px">${esc(q.guess)}</p>`:""}${q.tip?`<p class="note">${esc(q.tip)}</p>`:""}`:""}
    ${prac.useLLM?`<h2>LLM 提示</h2>${prac.llmBusy?`<p class="note">正在想…</p>`:prac.llm?`<ul>${prac.llm.map(x=>`<li>${esc(x)}</li>`).join("")}</ul>`:prac.llmErr?`<p class="err">${esc(prac.llmErr)}</p><button id="prCueRetry">再试一次</button>`:`<button id="prCueRetry">生成提示</button>`}`:""}
    ${!prac.usePts&&!prac.useLLM?`<p class="note">两种提示都关着，勾选上面任意一种就会显示。</p>`:""}`}
  <h2>你的回答</h2><p id="prAns" lang="en">${esc(said())||'<span class="note">说话后会出现在这里</span>'}</p>
  <div class="row"><button id="prNext" class="${d?"main":""}">下一题</button><button id="prEnd">结束</button></div>`;
  modeBind();if($("prCueRetry"))$("prCueRetry").onclick=()=>{prac.llm=null;prac.llmErr="";maybeCue()};
  $("prRead").onclick=()=>speak(q.q);$("prHide").onchange=e=>{prac.hide=e.target.checked;prac.open=false;drawPrac()};
  if($("prShow"))$("prShow").onclick=()=>{prac.open=true;drawPrac()};
  if($("prDone"))$("prDone").onclick=()=>{prac.ms=pTime();prac.t0=0;prac.done=measure();drawPrac()};
  $("prNext").onclick=()=>{prac.cur=null;prac.t0=0;drawPrac()};$("prEnd").onclick=()=>{prac.on=false;prac.cur=null;prac.t0=0;drawPrac()};
  if($("prAI"))$("prAI").onclick=()=>busy($("prAI"),$("prFb"),async()=>{const f=await run("review",{question:q.q,points:(q.pts||[]).join("\n"),text:d.text});$("prFb").innerHTML=[["good","说得好的"],["better","下次这样改"],["missed","没讲到的"]].filter(([k])=>f[k]?.length).map(([k,n])=>`<h2>${n}</h2><ul>${f[k].map(x=>`<li>${esc(x)}</li>`).join("")}</ul>`).join("")});
  if(prac.t0)tick();
}
function fbHtml(d){const s=Math.round(prac.ms/1000);
  return `<h2>这一遍</h2><ul><li>用时 ${Math.floor(s/60)} 分 ${s%60} 秒${s>120?"，偏长，砍掉一段背景":s<45&&d.words?"，偏短，加一个具体例子":""}</li><li>${d.words} 个词${d.wpm?`，每分钟约 ${d.wpm} 个${d.wpm>170?"，有点快":d.wpm<90?"，有点慢":""}`:""}</li>${d.fill.length?`<li>口头词：${d.fill.map(([f,n])=>`${esc(f)} ${n} 次`).join("，")}（听写会漏掉一些 um）</li>`:""}</ul>
  <h2>要点讲到了吗</h2><ul style="list-style:none;padding:0">${d.pts.map(x=>`<li>${x.ok?"✓":"○"} ${esc(x.p)}</li>`).join("")}</ul><p class="note">按关键词粗略判断，换了说法可能认不出来。</p>
  ${model("chat").ready?`<button id="prAI" ${d.words<15?"disabled":""}>详细点评</button><div id="prFb"></div>`:'<p class="note">在设置里下载“会议分析”模型后，这里可以有详细点评。</p>'}`}
const rand=()=>{const a=bank.questions.filter(q=>q!==prac.last);return prac.last=a[Math.floor(Math.random()*a.length)]};
function speak(t){const v=speechSynthesis.getVoices().filter(v=>v.lang.startsWith("en")&&v.localService);if(!v.length){toast("这台电脑没有装英文朗读语音");return}const u=new SpeechSynthesisUtterance(t);u.voice=v[0];u.lang=v[0].lang;u.rate=.95;speechSynthesis.cancel();speechSynthesis.speak(u)}
if("speechSynthesis" in window)speechSynthesis.getVoices();
const bankHtml=()=>`<h2>题库：${esc(bank.name||"")}（${bank.questions.length} 题）</h2><div class="row"><button id="bkLoad">导入题库</button><button class="quiet" id="bkReset">换回示例</button><input type="file" id="bkFile" accept=".json" hidden></div><div class="ph" style="margin-top:8px">${bank.questions.map(q=>`<button data-q="${esc(q.id)}"><b lang="en" style="font-weight:500">${esc(q.q)}</b><span>${esc(q.zh||"")}</span></button>`).join("")}</div>`;
function bankBind(){
  $("bkLoad").onclick=()=>$("bkFile").click();
  $("bkFile").onchange=async e=>{const f=e.target.files[0];if(!f)return;try{const j=JSON.parse(await f.text());if(!Array.isArray(j.questions)||!j.questions.length||j.questions.some(q=>!q.q))throw 0;await run("saveBank",{data:j});bank=null;toast("题库导入好了")}catch(x){toast(x.message||"这个文件不是题库")}drawPrac()};
  $("bkReset").onclick=async()=>{if(confirm("换回示例题库？你导入的题库会从程序里删掉。")){await go("saveBank",{data:null});bank=null;drawPrac()}};
  for(const b of $("p-prac").querySelectorAll("[data-q]"))b.onclick=async()=>{const q=bank.questions.find(x=>x.id===b.dataset.q);if(!prac.on||!S.listening){prac.on=true;$("ask").hidden=true;await go("start",{text:S.settings.mode})}pick(q)};
}

// ---- settings ----
let dev=null;
async function drawSet(fresh){
  if(tab!=="set")return;if(fresh||!dev){dev=await run("devices").catch(()=>({mic:[],out:[]}))}
  const p=$("p-set");if(!fresh&&p.contains(document.activeElement)&&/INPUT|SELECT|TEXTAREA/.test(document.activeElement.tagName))return;
  const s=S.settings,opt=(a,v)=>`<option value="">跟随系统默认</option>`+a.map(x=>`<option ${x===v?"selected":""}>${esc(x)}</option>`).join("");
  const rep=$("stOut")?.innerHTML||"";
  p.innerHTML=`<h2>你的声音</h2>${S.voice?`<p>${esc(S.voice.made)} 录的，用了 ${Math.round(S.voice.seconds)} 秒。</p>`:"<p>还没录。</p>"}<div class="row"><button data-enroll ${S.listening?"disabled":""}>${S.voice?"重新录":"开始录"}</button>${S.voice?'<button id="vDel" class="quiet">删掉</button>':""}</div>
  <label style="display:block;margin-top:10px">认你的松紧：<b id="thV">${s.threshold.toFixed(2)}</b><input type="range" id="th" min="0.35" max="0.7" step="0.01" value="${s.threshold}" style="width:100%"></label><p class="note">常把你当成别人，往左调；常把别人当成你，往右调。鼠标停在字幕左边的“我 / 对方”上，能看到每句的分数。</p>
  <h2>别人怎么叫你</h2><input type="text" id="nm" value="${esc((s.names||[]).join(", "))}" placeholder="例如 Alex, Alec"><p class="note">用逗号隔开。听写常把名字写错，把看到的错法也加进来，叫到你时才会提醒。</p>
  <h2>声音设备</h2><label>麦克风<select id="dMic">${opt(dev.mic,s.mic)}</select></label><label>电脑声音从哪里出来<select id="dOut">${opt(dev.out,s.out)}</select></label><p class="note">改了以后，停止再开始才生效。线上会议建议戴耳机。</p>
  <h2>显示</h2><label class="row"><input type="checkbox" id="tr" ${s.translate?"checked":""}> 自动把对方的话翻译成中文</label><label>字幕大小 <input type="range" id="fs" min="14" max="30" value="${s.font}" style="width:60%;vertical-align:middle"></label>
  <h2>模型</h2>${S.models.map(m=>`<div class="mod"><b>${esc(m.title)}</b><p class="note">${esc(m.note)}<br>${esc(m.license)}</p>${dl(m.key)}${m.ready&&m.key!=="asr"?`<button class="quiet" data-delm="${m.key}">删掉这个模型</button>`:""}</div>`).join("")}
  <h2>自检</h2><p class="note">用自带的录音把每一步跑一遍，不录你说话，只看一下麦克风有没有声音。</p><button id="st">开始自检</button><div id="stOut">${rep}</div>
  <h2>数据</h2><p class="note">字幕只在内存里，关掉程序就没了，除非你点“存成文字”。录音从不保存。给别人的会议做记录前，请先告诉对方，也看一下公司的规定。</p><div class="row"><button id="od">打开数据文件夹</button><button id="qt" class="quiet">退出程序</button></div><p class="note" style="margin-top:10px">会议助手 ${esc(S.version)}</p>`;
  const on=(i,f)=>{if($(i))$(i).onchange=f};
  $("th").oninput=e=>$("thV").textContent=(+e.target.value).toFixed(2);on("th",e=>save({threshold:+e.target.value}));
  on("nm",e=>save({names:e.target.value.split(/[,，、]/).map(x=>x.trim()).filter(Boolean)}));
  on("dMic",e=>save({mic:e.target.value}));on("dOut",e=>save({out:e.target.value}));on("tr",e=>save({translate:e.target.checked}));
  $("fs").oninput=e=>document.documentElement.style.setProperty("--fs",e.target.value+"px");on("fs",e=>save({font:+e.target.value}));
  if($("vDel"))$("vDel").onclick=()=>{if(confirm("删掉你的声音样本？以后要重新录。"))go("deleteVoice")};
  for(const b of p.querySelectorAll("[data-delm]"))b.onclick=()=>{if(confirm("删掉后要用得重新下载。确定吗？"))go("deleteModel",{key:b.dataset.delm})};
  $("st").onclick=()=>busy($("st"),$("stOut"),async()=>{const t=await run("selftest");$("stOut").innerHTML=`<pre>${esc(t)}</pre><button data-copy="${esc(t)}">复制报告</button>`});
  $("od").onclick=()=>go("openData");$("qt").onclick=()=>{if(confirm("退出会议助手？"))go("quit").then(()=>document.body.innerHTML="<p style='padding:40px'>已经退出，可以关掉这个窗口了。</p>")};
}

// ---- events ----
function onEvent(e){
  switch(e.type){
    case"state":{const was=S;S=e;drawTop();if(!(S.enrolling&&was?.enrolling))drawSetup();drawSum();
      if(tab==="set")drawSet(false);
      if(tab==="prac"&&(!was||was.listening!==S.listening||was.settings.mode!==S.settings.mode||!!was.voice!==!!S.voice))drawPrac();
      if(was&&!S.voice!==!was.voice)drawSetup();break}
    case"all":L=new Map(e.lines.map(l=>[l.id,l]));$("lines").innerHTML="";sorted().forEach(place);sumData=e.analysis;$("save").hidden=$("clear").hidden=!L.size;if(S){drawSetup();drawSum()}break;
    case"line":onLine(e.line);if(!$("setup").hidden)drawSetup();break;
    case"drop":L.delete(e.id);document.getElementById("l"+e.id)?.remove();break;
    case"clear":L.clear();$("lines").innerHTML="";$("ask").hidden=true;sumData=null;$("save").hidden=$("clear").hidden=true;$("qBox").innerHTML="";break;
    case"level":level(e);break;
    case"enroll":enroll(e);break;
    case"ai":aiBusy=e.busy;drawSum();break;
    case"analysis":sumData=e.analysis;drawSum();break;
    case"toast":toast(e.text);break;
  }
}
const es=new EventSource("/events?t="+encodeURIComponent(TOKEN));
es.onmessage=m=>onEvent(JSON.parse(m.data));
es.onerror=()=>{$("gap").textContent="和程序断开了，请重新打开会议助手"};
es.onopen=()=>{$("gap").textContent=""};
show("speak");
