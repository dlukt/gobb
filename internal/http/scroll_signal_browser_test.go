package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"testing"
	"time"
)

// Real scroll state plus controlled frame delivery for coalescing/cancellation.
// The latter exposes stale callbacks that normal browser scheduling suppresses.
func TestDatastarScrollSignalsBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium unavailable; set CHROME to run scroll state regression")
	}
	inner := browserHome(t, "scroll")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/scroll-signals.css":
			w.Header().Set("Content-Type", "text/css")
			_, _ = fmt.Fprint(w, `.scroll-source { height:120px; overflow:auto; } .scroll-source.short { height:80px; } .scroll-content { height:1400px; } .scroll-content.grown { height:2000px; } .scroll-spacer { height:1600px; }`)
		case "/scroll-signal-morph":
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<section id="scroll-owner" class="scroll-source" data-dsx-scroll__window__enter.120__exit.72="y=panelY;max=panelMax;direction=panelDirection;past=panelPast"><div id="scroll-content" class="scroll-content"></div></section>`)
		default:
			inner.ServeHTTP(w, r)
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, chrome,
		"--headless=new", "--disable-gpu", "--no-sandbox",
		"--remote-debugging-port=0", "--remote-allow-origins=*",
		"--user-data-dir="+t.TempDir(), "about:blank",
	)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var browser *cdpConn
	defer func() {
		if browser != nil {
			closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer closeCancel()
			_ = browser.call(closeCtx, "Browser.close", map[string]any{}, nil)
			browser.Close()
		}
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	}()
	wsURL, err := waitDevtools(ctx, stderr)
	if err != nil {
		t.Fatal(err)
	}
	browser, err = dialCDP(ctx, wsURL)
	if err != nil {
		t.Fatal(err)
	}
	var target struct {
		TargetID string `json:"targetId"`
	}
	if err := browser.call(ctx, "Target.createTarget", map[string]any{"url": "about:blank"}, &target); err != nil {
		t.Fatal(err)
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := browser.call(ctx, "Target.attachToTarget",
		map[string]any{"targetId": target.TargetID, "flatten": true}, &attached); err != nil {
		t.Fatal(err)
	}
	session := attached.SessionID
	call := func(method string, params map[string]any) {
		t.Helper()
		if err := browser.callSession(ctx, session, method, params, nil); err != nil {
			t.Fatal(err)
		}
	}
	run := func(expression string) {
		t.Helper()
		var result struct {
			Exception json.RawMessage `json:"exceptionDetails"`
		}
		if err := browser.callSession(ctx, session, "Runtime.evaluate", map[string]any{
			"expression": expression, "awaitPromise": true,
		}, &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Exception) != 0 {
			t.Fatalf("scroll state JS failed: %s", result.Exception)
		}
	}
	assert := func(expression string) {
		t.Helper()
		message, _ := json.Marshal(expression)
		run(`if (!(` + expression + `)) throw new Error(` + string(message) + `)`)
	}
	wait := func(expression string) {
		t.Helper()
		if err := browser.waitExpr(ctx, session, expression); err != nil {
			var state string
			_ = browser.evalInto(ctx, session, `JSON.stringify({url: location.href,
				panelY: window.__get?.('panelY'), direction: window.__get?.('panelDirection'),
				frames: window.__held?.size, errors: window.__validationErrors, csp: window.__scrollCSP})`, &state)
			t.Fatalf("%v; scroll state: %s", err, state)
		}
	}

	call("Page.enable", map[string]any{})
	call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `
        window.__scrollCSP = []; window.__validationErrors = []; window.__listeners = []; window.__observers = [];
        document.addEventListener('securitypolicyviolation', e => window.__scrollCSP.push(e.violatedDirective + ' ' + e.blockedURI));
        window.addEventListener('error', e => { window.__validationErrors.push(e.error?.message || e.message); e.preventDefault(); });
        const add = EventTarget.prototype.addEventListener, remove = EventTarget.prototype.removeEventListener;
        EventTarget.prototype.addEventListener = function(type, listener, options) {
            if (new Error().stack.includes('/assets/js/extensions/scroll.js')) window.__listeners.push({target:this,type,listener,passive:options?.passive,removed:false});
            return add.call(this,type,listener,options);
        };
        EventTarget.prototype.removeEventListener = function(type, listener, options) {
            for (const record of window.__listeners) if(record.target===this && record.type===type && record.listener===listener) record.removed=true;
            return remove.call(this,type,listener,options);
        };
        const NativeResize = window.ResizeObserver;
        window.ResizeObserver = class extends NativeResize {
            constructor(callback) { super(callback); if (new Error().stack.includes('/assets/js/extensions/scroll.js')) window.__observers.push({observer:this,disconnected:false}); }
            disconnect() { super.disconnect(); const record=window.__observers.find(r=>r.observer===this); if(record) record.disconnected=true; }
        };
        window.__nativeRAF = window.requestAnimationFrame.bind(window);
        const nativeCancel=window.cancelAnimationFrame.bind(window);
        window.__hold=false; window.__held=new Map(); window.__frameId=1000000; window.__requests=0; window.__canceled=[];
        window.requestAnimationFrame = callback => {
            if(!window.__hold) return window.__nativeRAF(callback);
            const id=++window.__frameId; window.__held.set(id,callback); window.__requests++; return id;
        };
        window.cancelAnimationFrame = id => {
            if(window.__held.delete(id)) window.__canceled.push(id); else nativeCancel(id);
        };
        window.__tick = () => new Promise(resolve=>window.__nativeRAF(()=>window.__nativeRAF(resolve)));
        window.__flush = () => { const pending=[...window.__held.values()]; window.__held.clear(); for(const callback of pending) callback(performance.now()); };`})
	call("Page.navigate", map[string]any{"url": srv.URL + "/"})
	wait(`document.getElementById('csp-probe')?.textContent === '1'`)
	run(`(async()=>{
        await import('/assets/js/extensions/scroll.js');
        window.__get=(await import('/assets/js/datastar.js')).getPath;
        if(window.__listeners.length) throw new Error('scroll module must be inert before opt-in');
        const css=document.createElement('link'); css.rel='stylesheet'; css.href='/scroll-signals.css';
        await new Promise(resolve=>{css.onload=resolve; document.head.append(css);});
        const root=document.createElement('section'); root.id='scroll-root';
        root.innerHTML=` + "`" + `
            <div data-signals="{panelY:0,panelMax:0,panelDirection:'idle',panelPast:false,outerY:0,innerY:0,windowY:0,windowMax:0,windowDirection:'idle',windowPast:false,wrongType:'no',unusedY:0}">
                <section id="scroll-owner" class="scroll-source" data-dsx-scroll="y=panelY;max=panelMax;direction=panelDirection;past=panelPast"><div id="scroll-content" class="scroll-content"></div></section>
                <section id="scroll-outer" class="scroll-source" data-dsx-scroll="y=outerY"><div class="scroll-content"><section id="scroll-inner" class="scroll-source" data-dsx-scroll="y=innerY"><div class="scroll-content"></div></section></div></section>
                <div id="scroll-window" data-dsx-scroll__window="y=windowY;max=windowMax;direction=windowDirection;past=windowPast"></div>
                <button id="scroll-change-source" data-on:click="@get('/scroll-signal-morph')">Reconfigure source</button>
                <div class="scroll-spacer"></div>
            </div>` + "`" + `;
        document.body.append(root);
        // Native position exists before Datastar attaches this owner.
        document.getElementById('scroll-owner').scrollTop=144;
        window.__patches=[]; document.addEventListener('datastar-signal-patch',e=>window.__patches.push(e.detail));
        window.__beforeScroll=JSON.stringify([location.href,history.length,{...localStorage},{...sessionStorage}]);
    })()`)
	wait(`window.__get('panelY')===144 && window.__get('panelDirection')==='idle' && window.__get('panelPast')===true && window.__get('panelMax')===1280`)
	run(`window.__tick()`)
	assert(`window.__listeners.filter(r=>r.type==='scroll').length===4 && window.__listeners.filter(r=>r.type==='scroll').every(r=>r.passive===true) && window.__get('windowY')===window.scrollY`)
	move := func(y int, direction string, past bool) {
		t.Helper()
		run(fmt.Sprintf(`document.getElementById('scroll-owner').scrollTop=%d`, y))
		wait(fmt.Sprintf(`window.__get('panelY')===%d && window.__get('panelDirection')===%q && window.__get('panelPast')===%v`, y, direction, past))
	}
	move(151, "idle", true)
	move(152, "down", true)
	move(149, "down", true)
	move(145, "down", true)
	move(144, "up", true)
	move(147, "up", true)
	move(152, "down", true)
	move(80, "up", true)
	move(64, "up", false)
	move(90, "down", false)
	move(96, "down", true)
	move(0, "idle", false)
	run(`document.getElementById('scroll-outer').scrollTop=80; document.getElementById('scroll-inner').scrollTop=120`)
	wait(`window.__get('outerY')===80 && window.__get('innerY')===120`)
	assert(`window.__get('panelY')===0 && window.__get('windowY')===0`)
	run(`document.getElementById('scroll-content').classList.add('grown'); document.getElementById('scroll-owner').dispatchEvent(new Event('dsx-scroll-refresh'))`)
	wait(`window.__get('panelMax')===1880`)
	call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 800, "height": 600, "deviceScaleFactor": 1, "mobile": false})
	wait(`window.__get('windowMax')===document.scrollingElement.scrollHeight-document.scrollingElement.clientHeight`)
	run(`window.__tick()`)

	// Multiple events and different offsets in one held frame publish only
	// the latest snapshot, and an unchanged frame performs no signal write.
	run(`(async()=>{
        window.__patches=[]; window.__hold=true; window.__requests=0;
        const owner=document.getElementById('scroll-owner');
        for(const y of [100,104,111]) { owner.scrollTop=y; owner.dispatchEvent(new Event('scroll')); }
        await window.__tick();
        if(window.__held.size!==1 || window.__requests!==1 || window.__get('panelY')!==0) throw new Error('scroll events must coalesce before publishing');
        window.__flush();
        if(window.__get('panelY')!==111 || window.__patches.filter(p=>Object.hasOwn(p,'panelY')).length!==1) throw new Error('one latest-value batch expected');
        owner.dispatchEvent(new Event('scroll')); await window.__tick(); window.__flush();
        if(window.__patches.length!==1) throw new Error('unchanged snapshot caused redundant writes');
        window.__hold=false;
    })()`)

	// Real server morph changes the attribute name/source and keeps output
	// paths. It must dispose the previous owner even if new apply runs first.
	run(`(async()=>{
        window.__hold=true;
        document.getElementById('scroll-owner').scrollTop=120;
        document.getElementById('scroll-owner').dispatchEvent(new Event('scroll'));
        await window.__tick();
        window.__oldFrame=[...window.__held.values()][0];
        window.__sameOwner=document.getElementById('scroll-owner');
        document.getElementById('scroll-change-source').click();
    })()`)
	wait(`document.getElementById('scroll-owner').hasAttribute('data-dsx-scroll__window__enter.120__exit.72') && window.__get('panelY')===window.scrollY && window.__held.size===0`)
	assert(`document.getElementById('scroll-owner')===window.__sameOwner && window.__canceled.length>0 && window.__observers.some(r=>r.disconnected)`)
	run(`window.__oldFrame(performance.now()); window.__hold=false; document.getElementById('scroll-owner').scrollTop=200; window.__tick()`)
	assert(`window.__get('panelY')===0`)
	run(`window.scrollTo(0,180)`)
	wait(`window.__get('windowY')===180 && window.__get('panelY')===180 && window.__get('panelDirection')==='down' && window.__get('panelPast')===true`)
	run(`window.scrollTo(0,100)`)
	wait(`window.__get('panelY')===100 && window.__get('panelDirection')==='up' && window.__get('panelPast')===true`)
	run(`window.scrollTo(0,72)`)
	wait(`window.__get('panelY')===72 && window.__get('panelPast')===false && window.__get('windowPast')===true`)
	run(`window.scrollTo(0,0)`)
	wait(`window.__get('panelY')===0 && window.__get('panelDirection')==='idle' && window.__get('windowDirection')==='idle' && window.__get('windowPast')===false`)
	run(`window.__tick()`)

	// Dispose all sources with pending frames, reuse an output on a new
	// owner, then deliberately deliver the old callbacks and verify no write.
	run(`(async()=>{
        window.__hold=true; window.scrollTo(0,80); await window.__tick();
        if(window.__held.size!==2) throw new Error('expected two window owners with queued work');
        window.__stale=[...window.__held.values()];
        document.getElementById('scroll-root').remove();
    })()`)
	assert(`window.__held.size===0 && window.__listeners.every(r=>r.removed) && window.__observers.every(r=>r.disconnected)`)
	run(`window.__hold=false;
        const replacement=document.createElement('section'); replacement.id='scroll-replacement'; replacement.className='scroll-source';
        replacement.setAttribute('data-dsx-scroll','y=panelY;max=panelMax;direction=panelDirection;past=panelPast');
        replacement.innerHTML='<div class="scroll-content"></div>'; document.body.append(replacement); replacement.scrollTop=7;`)
	wait(`window.__get('panelY')===7 && window.__get('panelDirection')==='idle' && window.__get('panelPast')===false`)
	run(`window.__patches=[]; for(const callback of window.__stale) callback(performance.now()); window.__tick()`)
	assert(`window.__get('panelY')===7 && window.__patches.length===0`)
	run(`document.getElementById('scroll-replacement').classList.add('short')`)
	wait(`window.__get('panelMax')===1320`)
	run(`document.getElementById('scroll-replacement').classList.remove('short');
		document.getElementById('scroll-replacement').replaceChildren();
		document.getElementById('scroll-replacement').dispatchEvent(new Event('dsx-scroll-refresh'))`)
	wait(`window.__get('panelMax')===0 && window.__get('panelY')===0 && window.__get('panelDirection')==='idle' && window.__get('panelPast')===false`)
	run(`document.getElementById('scroll-replacement').innerHTML='<div class="scroll-content"></div>';
		document.getElementById('scroll-replacement').scrollTop=7;
		document.getElementById('scroll-replacement').dispatchEvent(new Event('dsx-scroll-refresh'));
		const band=document.createElement('section'); band.id='scroll-band'; band.className='scroll-source';
		band.setAttribute('data-signals',"{band:{y:0,max:0,direction:'up',past:true}}");
		band.setAttribute('data-dsx-scroll__enter.120__exit.72__distance.12','y=band.y;max=band.max;direction=band.direction;past=band.past');
		band.innerHTML='<div class="scroll-content"></div>'; document.body.append(band); band.scrollTop=80;`)
	wait(`window.__get('panelY')===7 && window.__get('band.y')===80 && window.__get('band.direction')==='idle' && window.__get('band.past')===true`)
	run(`document.getElementById('scroll-band').scrollTop=91`)
	wait(`window.__get('band.y')===91 && window.__get('band.direction')==='idle'`)
	run(`document.getElementById('scroll-band').scrollTop=92`)
	wait(`window.__get('band.y')===92 && window.__get('band.direction')==='down'`)
	run(`document.getElementById('scroll-band').scrollTop=80`)
	wait(`window.__get('band.y')===80 && window.__get('band.direction')==='up' && window.__get('band.past')===true`)
	run(`document.getElementById('scroll-band').scrollTop=72`)
	wait(`window.__get('band.y')===72 && window.__get('band.past')===false`)
	run(`document.getElementById('scroll-band').remove()`)

	// Public attribute validation must fail before acquiring listeners or
	// overwriting another owner's output, including unsafe prototype paths.
	invalid := []struct{ attr, value string }{
		{"data-dsx-scroll", "y=wrongType"},
		{"data-dsx-scroll", "direction=panelY"},
		{"data-dsx-scroll", "past=panelY"},
		{"data-dsx-scroll", "y=missingScrollSignal"},
		{"data-dsx-scroll", "y=__proto__.polluted"},
		{"data-dsx-scroll", "y=panelY"},
		{"data-dsx-scroll", "y=unusedY;max=unusedY"},
		{"data-dsx-scroll__enter.32", "y=unusedY"},
		{"data-dsx-scroll__distance.0", "y=unusedY"},
	}
	for i, c := range invalid {
		run(fmt.Sprintf(`window.__invalid=document.createElement('div'); window.__invalid.setAttribute(%q,%q); document.body.append(window.__invalid)`, c.attr, c.value))
		wait(fmt.Sprintf(`window.__validationErrors.length===%d`, i+1))
		run(`window.__invalid.remove()`)
	}
	assert(`window.__validationErrors.every(message=>message.includes('dsx-scroll')) && window.__get('panelY')===7 && ({}).polluted===undefined`)
	run(`(async()=>{
        window.__hold=true;
        document.getElementById('scroll-replacement').dispatchEvent(new Event('dsx-scroll-refresh'));
        await window.__tick();
        if(window.__held.size!==1) throw new Error('refresh must schedule one frame');
        document.getElementById('scroll-replacement').removeAttribute('data-dsx-scroll');
    })()`)
	assert(`window.__held.size===0 && window.__listeners.every(r=>r.removed) && window.__observers.every(r=>r.disconnected)`)
	run(`window.__hold=false; document.getElementById('scroll-replacement').scrollTop=100; window.__tick()`)
	assert(`window.__get('panelY')===7 && window.__scrollCSP.length===0 && !document.documentElement.hasAttribute('data-nonce') && window.__beforeScroll===JSON.stringify([location.href,history.length,{...localStorage},{...sessionStorage}])`)
}
