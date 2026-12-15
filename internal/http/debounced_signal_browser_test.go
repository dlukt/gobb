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

// Test actual input/SSE/computed state with native timers, then control only
// this module's timer delivery to expose stale callbacks and ownership errors.
func TestDatastarDebouncedSignalsBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium unavailable; set CHROME to run debounced signal regression")
	}
	inner := browserHome(t, "debounce")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/debounced-signal-preset":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "event: datastar-patch-signals\ndata: signals {\"raw\":\"server preset\",\"numRaw\":0,\"boolRaw\":false}\n\n")
		case "/debounced-signal-morph":
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<div id="debounce-owner" data-dsx-debounce__delay.75ms="otherRaw -> otherOut"></div>`)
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
			t.Fatalf("debounced state JS failed: %s", result.Exception)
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
				source: window.__get?.('raw'), output: window.__get?.('settled'),
				timers: window.__held?.size, errors: window.__validationErrors, csp: window.__debouncedCSP})`, &state)
			t.Fatalf("%v; debounced state: %s", err, state)
		}
	}

	call("Page.enable", map[string]any{})
	call("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true})
	call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `
        window.__debouncedCSP=[]; window.__validationErrors=[]; window.__timers=[]; window.__held=new Map(); window.__hold=false; window.__timerId=1000000;
        document.addEventListener('securitypolicyviolation',e=>window.__debouncedCSP.push(e.violatedDirective+' '+e.blockedURI));
        window.addEventListener('error',e=>{window.__validationErrors.push(e.error?.message||e.message);e.preventDefault();});
        window.__nativeTimeout=window.setTimeout.bind(window); const nativeClear=window.clearTimeout.bind(window);
        window.setTimeout=(callback,delay,...args)=>{
            // Count the extension's own timers. Core can schedule plugin
            // registration with the module farther down the call stack.
            const caller = new Error().stack.split('\n')[2];
            if(!caller?.includes('/assets/js/extensions/debounce.js:')) return window.__nativeTimeout(callback,delay,...args);
            const record={callback:()=>callback(...args),delay,canceled:false,fired:false};
            if(window.__hold) {record.id=++window.__timerId;window.__held.set(record.id,record);}
            else record.id=window.__nativeTimeout(()=>{record.fired=true;callback(...args);},delay);
            window.__timers.push(record);return record.id;
        };
        window.clearTimeout=id=>{
            const record=window.__timers.find(t=>t.id===id);if(record)record.canceled=true;
            if(!window.__held.delete(id)) nativeClear(id);
        };
        window.__flush=()=>{
            const pending=[...window.__held.values()];window.__held.clear();
            for(const record of pending) {record.fired=true;record.callback();}
        };
        window.__pause=ms=>new Promise(resolve=>window.__nativeTimeout(resolve,ms));`})
	call("Page.navigate", map[string]any{"url": srv.URL + "/"})
	wait(`document.getElementById('csp-probe')?.textContent==='1'`)
	call("Page.bringToFront", map[string]any{})
	run(`(async()=>{
        await import('/assets/js/extensions/debounce.js');
        const core=await import('/assets/js/datastar.js');window.__get=core.getPath;window.__merge=core.mergePaths;
        if(window.__timers.length)throw new Error('module must be inert without opt-in');
        const root=document.createElement('section');root.id='debounced-root';
        root.innerHTML=` + "`" + `
            <div data-signals="{raw:'',settled:'',numRaw:0,numOut:0,boolRaw:false,boolOut:false,unrelated:0,otherRaw:'new source',otherOut:'SSR other',thirdRaw:'third source',computedRaw:' First ',computedOut:'SSR computed',drafts:{term:'nested initial'},view:{settled:'SSR nested'},loopOut:'seed',a:1,b:0,c:0,d:0,e:0,_localRaw:0,_localOut:-1,wrongType:4,unused:'',badNumber:0}">
                <input id="debounced-input" data-bind:raw>
                <div id="debounce-owner" data-dsx-debounce__delay.300ms="raw -> settled"></div>
                <div data-dsx-debounce__delay.300ms="numRaw -> numOut"></div>
                <div data-dsx-debounce__delay.300ms="boolRaw -> boolOut"></div>
                <output id="debounced-text" data-text="$settled"></output>
                <button id="debounced-preset" data-on:click="$raw = 'button preset'">Preset</button>
                <button id="debounced-server" data-on:click="@get('/debounced-signal-preset')">Server preset</button>
                <button id="debounced-morph" data-on:click="@get('/debounced-signal-morph')">Reconfigure</button>
            </div>` + "`" + `;
        document.body.append(root);window.__patches=[];
        document.addEventListener('datastar-signal-patch',e=>window.__patches.push(e.detail));
        window.__before=JSON.stringify([location.href,history.length,{...localStorage},{...sessionStorage}]);
        window.__add=(id,pair,modifier='')=>{
            const owner=document.createElement('div');owner.id=id;owner.setAttribute('data-dsx-debounce'+modifier,pair);root.append(owner);return owner;
        };
    })()`)
	wait(`window.__get('numRaw')===0 && document.getElementById('debounced-text').textContent===''`)
	assert(`window.__timers.length===0`)
	run(`window.__patches=[];window.__literal='<img src=x onerror="throw 1"> \\ $raw quoted';
        const input=document.getElementById('debounced-input');
        for(const text of ['a','ab',window.__literal]) {input.value=text;input.dispatchEvent(new Event('input',{bubbles:true}));}
        window.__merge([['numRaw',42],['boolRaw',true]]);window.__merge([['numRaw',-3.5],['unrelated',1]]);`)
	assert(`window.__get('raw')===window.__literal && window.__get('settled')==='' && window.__get('numOut')===0 && window.__get('boolOut')===false`)
	wait(`window.__get('settled')===window.__literal && window.__get('numOut')===-3.5 && window.__get('boolOut')===true`)
	assert(`['settled','numOut','boolOut'].every(key=>window.__patches.filter(p=>Object.hasOwn(p,key)).length===1) && document.getElementById('debounced-text').textContent===window.__literal && document.getElementById('debounced-text').children.length===0`)
	run(`document.getElementById('debounced-preset').click()`)
	assert(`window.__get('raw')==='button preset' && window.__get('settled')===window.__literal`)
	wait(`window.__get('settled')==='button preset'`)
	run(`document.getElementById('debounced-server').click()`)
	wait(`window.__get('raw')==='server preset' && window.__get('settled')==='server preset' && window.__get('numOut')===0 && window.__get('boolOut')===false`)

	// Hold only the module's timers. Driver waits and Core transport remain
	// native; cancellation and exact configured delays are now observable.
	run(`window.__hold=true;window.__patches=[];
        window.__merge([['raw','first pending']]);window.__old=[...window.__held.values()][0];
        window.__merge([['raw','latest pending']]);window.__current=[...window.__held.values()][0];
        window.__old.callback();`)
	assert(`window.__old.canceled && window.__held.size===1 && window.__held.has(window.__current.id) && window.__current.delay===300 && window.__get('settled')==='server preset'`)
	run(`window.__merge([['unrelated',2],['newSibling',1]]);window.__merge([['unrelated',null]])`)
	assert(`window.__held.size===1 && window.__held.has(window.__current.id)`)
	run(`window.__merge([['raw','server preset']])`)
	assert(`window.__held.size===0 && window.__current.canceled && window.__get('settled')==='server preset'`)
	run(`window.__merge([['raw','']]);window.__flush()`)
	assert(`window.__get('settled')==='' && window.__held.size===0`)
	// Deliberate ownership violation verifies that output comparisons did
	// not create an effect subscription; applications must not do this.
	run(`window.__merge([['settled','diagnostic external write']])`)
	assert(`window.__held.size===0`)
	run(`window.__merge([['raw','recover output']]);window.__flush()`)
	assert(`window.__get('settled')==='recover output' && window.__held.size===0`)

	run(`const computed=document.createElement('div');computed.setAttribute('data-computed:dbcanonical',"$computedRaw.trim().toLowerCase()");document.getElementById('debounced-root').append(computed)`)
	wait(`window.__get('dbcanonical')==='first'`)
	run(`window.__add('debounced-computed','dbcanonical -> computedOut')`)
	assert(`window.__get('computedOut')==='SSR computed' && window.__held.size===1 && [...window.__held.values()][0].delay===300`)
	run(`window.__merge([['computedRaw','  NEXT  ']]);window.__flush()`)
	assert(`window.__get('computedOut')==='next' && window.__held.size===0`)
	run(`window.__add('debounced-nested','drafts.term -> view.settled','__delay.45ms')`)
	assert(`window.__get('view.settled')==='SSR nested' && window.__held.size===1 && [...window.__held.values()][0].delay===45`)
	run(`window.__nestedTimer=[...window.__held.values()][0];window.__merge([['drafts.sibling',1]])`)
	assert(`window.__held.has(window.__nestedTimer.id)`)
	run(`window.__merge([['drafts',null]]);window.__nestedTimer.callback()`)
	assert(`window.__nestedTimer.canceled && window.__held.size===0 && window.__get('drafts')===undefined && window.__get('view.settled')==='SSR nested'`)
	run(`window.__merge([['drafts',{term:'nested restored'}]])`)
	assert(`window.__held.size===1 && [...window.__held.values()][0].delay===45`)
	run(`window.__flush()`)
	assert(`window.__get('view.settled')==='nested restored' && window.__held.size===0`)

	// Runtime invalid values cancel a valid pending publication; values are
	// never coerced into strings or code. A valid same-type value recovers.
	run(`for(const value of [null,{},[],true,'wrong type',NaN,Infinity,-Infinity,()=>{throw new Error('must not execute source')}]) {
            window.__merge([['numRaw',9]]);const stale=[...window.__held.values()][0];
            window.__merge([['numRaw',value]]);stale.callback();
            if(window.__held.size!==0 || window.__get('numOut')!==0)throw new Error('invalid source published or left a timer: '+String(value)+'; pending='+window.__held.size+'; output='+window.__get('numOut'));
        }
        window.__merge([['numRaw',-12.5]]);window.__flush();`)
	assert(`window.__get('numOut')===-12.5 && window.__held.size===0`)
	run(`window.__add('debounced-zero','_localRaw -> _localOut','__delay.0ms')`)
	assert(`window.__get('_localOut')===-1 && window.__held.size===1 && [...window.__held.values()][0].delay===0`)
	run(`window.__merge([['_localRaw',1]]);window.__merge([['_localRaw',2]]);window.__flush()`)
	assert(`window.__get('_localOut')===2 && window.__held.size===0`)

	run(`window.__add('debounced-chain-one','a -> b');window.__add('debounced-chain-two','b -> c')`)
	assert(`window.__held.size===1 && window.__get('b')===0 && window.__get('c')===0`)
	run(`window.__flush()`)
	assert(`window.__get('b')===1 && window.__get('c')===0 && window.__held.size===1`)
	run(`window.__flush();window.__add('debounced-fan-one','a -> d');window.__add('debounced-fan-two','a -> e')`)
	assert(`window.__get('c')===1 && window.__held.size===2`)
	run(`window.__flush()`)
	assert(`window.__get('d')===1 && window.__get('e')===1 && window.__held.size===0`)

	invalid := []struct{ attr, value string }{
		{"data-dsx-debounce", "raw -> raw"},
		{"data-dsx-debounce", "c -> a"},
		{"data-dsx-debounce", "b -> a"},
		{"data-dsx-debounce", "raw -> settled"},
		{"data-dsx-debounce", "raw -> wrongType"},
		{"data-dsx-debounce", "missing -> unused"},
		{"data-dsx-debounce", "__proto__.polluted -> unused"},
		{"data-dsx-debounce", "raw -> raw.child"},
		{"data-dsx-debounce", "raw -> unused -> settled"},
		{"data-dsx-debounce__delay.10s", "raw -> unused"},
		{"data-dsx-debounce__delay.60001ms", "raw -> unused"},
		{"data-dsx-debounce__delay", "raw -> unused"},
		{"data-dsx-debounce__throttle.10ms", "raw -> unused"},
	}
	for i, c := range invalid {
		run(fmt.Sprintf(`window.__invalid=document.createElement('div');window.__invalid.setAttribute(%q,%q);document.getElementById('debounced-root').append(window.__invalid)`, c.attr, c.value))
		wait(fmt.Sprintf(`window.__validationErrors.length===%d`, i+1))
		run(`window.__invalid.remove()`)
	}
	assert(`window.__validationErrors.every(message=>message.includes('dsx-debounce')) && window.__held.size===0 && ({}).polluted===undefined`)
	// A computed source can hide application feedback from the path graph.
	// Publishing once must not start an endless self-scheduling timer chain.
	run(`const feedback=document.createElement('div');feedback.setAttribute('data-computed:dbfeedback',"$loopOut + '!'");document.getElementById('debounced-root').append(feedback)`)
	wait(`window.__get('dbfeedback')==='seed!'`)
	run(`window.__add('debounced-feedback','dbfeedback -> loopOut')`)
	assert(`window.__held.size===1`)
	run(`window.__flush()`)
	assert(`window.__get('loopOut')==='seed!' && window.__get('dbfeedback')==='seed!!' && window.__held.size===0`)

	// Real server morph changes source, output and delay on the same node.
	run(`window.__merge([['raw','obsolete morph value']]);window.__beforeMorph=[...window.__held.values()][0];window.__sameOwner=document.getElementById('debounce-owner');document.getElementById('debounced-morph').click()`)
	wait(`document.getElementById('debounce-owner').hasAttribute('data-dsx-debounce__delay.75ms') && window.__held.size===1 && [...window.__held.values()][0].delay===75`)
	assert(`document.getElementById('debounce-owner')===window.__sameOwner && window.__beforeMorph.canceled && window.__get('otherOut')==='SSR other' && window.__get('settled')==='recover output'`)
	run(`window.__beforeMorph.callback();window.__flush()`)
	assert(`window.__get('otherOut')==='new source' && window.__get('settled')==='recover output' && window.__held.size===0`)
	run(`window.__merge([['otherRaw','obsolete before reconfigure']]);window.__beforeValue=[...window.__held.values()][0];
        document.getElementById('debounce-owner').setAttribute('data-dsx-debounce__delay.75ms','thirdRaw -> otherOut');
        window.__beforeValue.callback();`)
	assert(`window.__beforeValue.canceled && window.__get('otherOut')==='new source' && window.__held.size===1`)
	run(`window.__beforeDelay=[...window.__held.values()][0];const owner=document.getElementById('debounce-owner');owner.removeAttribute('data-dsx-debounce__delay.75ms');owner.setAttribute('data-dsx-debounce__delay.15ms','thirdRaw -> otherOut');window.__beforeDelay.callback()`)
	assert(`window.__beforeDelay.canceled && window.__held.size===1 && [...window.__held.values()][0].delay===15 && window.__get('otherOut')==='new source'`)
	run(`window.__flush();window.__merge([['thirdRaw','removed pending']]);window.__beforeRemoval=[...window.__held.values()][0];document.getElementById('debounce-owner').remove()`)
	assert(`window.__beforeRemoval.canceled && window.__held.size===0 && window.__get('otherOut')==='third source'`)
	run(`window.__beforeRemoval.callback();window.__merge([['thirdRaw','after removal']])`)
	assert(`window.__get('otherOut')==='third source' && window.__held.size===0`)

	// Parent removal disposes all effects/graph edges. Canceled callbacks
	// cannot write, and an output path can be claimed by a replacement.
	run(`window.__merge([['a',2],['computedRaw','last queued']]);window.__removed=[...window.__held.values()];document.getElementById('debounced-root').remove()`)
	assert(`window.__removed.length===4 && window.__removed.every(record=>record.canceled) && window.__held.size===0`)
	run(`for(const record of window.__removed)record.callback();window.__merge([['a',3],['computedRaw','after parent removal']])`)
	assert(`window.__get('b')===1 && window.__get('computedOut')==='next' && window.__held.size===0`)
	run(`const replacement=document.createElement('div');replacement.id='debounced-replacement';replacement.setAttribute('data-dsx-debounce','a -> b');document.body.append(replacement)`)
	assert(`window.__held.size===1`)
	run(`window.__flush();window.__merge([['a',4]]);window.__attributeRemoved=[...window.__held.values()][0];document.getElementById('debounced-replacement').removeAttribute('data-dsx-debounce')`)
	assert(`window.__get('b')===3 && window.__attributeRemoved.canceled && window.__held.size===0`)
	run(`window.__attributeRemoved.callback();window.__merge([['a',5]])`)
	assert(`window.__get('b')===3 && window.__held.size===0 && window.__debouncedCSP.length===0 && !document.documentElement.hasAttribute('data-nonce') && window.__before===JSON.stringify([location.href,history.length,{...localStorage},{...sessionStorage}])`)
}
