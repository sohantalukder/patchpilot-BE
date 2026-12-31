package monitor

import (
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

const anrSample = `----- pid 4242 at 2027-01-01 10:00:00.000 -----
Cmd line: com.example.app

DALVIK THREADS (2):
"main" prio=5 tid=1 Sleeping
  | group="main" sCount=1 ucsCount=0 flags=1 obj=0x72a0 self=0xb400
  | sysTid=4242 nice=-10 cgrp=top-app sched=0/0 handle=0x7f
  native: #00 pc 000000000004e0e8  /apex/com.android.runtime/lib64/bionic/libc.so (syscall+24) (BuildId: 058e3ec96fa600fb840a6a6956c6b64e)
  native: #01 pc 0000000000012340  /data/app/~~x==/com.example.app-y==/lib/arm64/libdemo.so (BuildId: aabbccdd11223344)
  at java.lang.Thread.sleep(Native method)
  - sleeping on <0x0b7f7a4e> (a java.lang.Object)
  at java.lang.Thread.sleep(Thread.java:450)
  at com.example.app.MainActivity.onClick(MainActivity.kt:42)

"Signal Catcher" daemon prio=10 tid=2 Runnable
  at a.b.c(Unknown Source)

----- end 4242 -----
"after" prio=5 tid=9 Runnable
`

func TestApplyANR(t *testing.T) {
	e := &Error{Exceptions: []Exception{{Type: "ApplicationNotResponding", Message: "Input dispatching timed out", Language: "jvm", Frames: []Frame{}}}}
	if err := ApplyReport(e, KindANR, []byte(anrSample)); err != nil {
		t.Fatal(err)
	}
	if len(e.Threads) != 2 || !e.Threads[0].Failing || e.Threads[1].Failing || e.Threads[1].Name != "Signal Catcher" {
		t.Fatalf("threads %+v", e.Threads)
	}
	x := e.Exceptions[0]
	if x.Type != "ApplicationNotResponding" || len(x.Frames) != 3 || x.Frames[2].Module != "com.example.app.MainActivity" ||
		x.Frames[2].Function != "onClick" || x.Frames[2].File != "MainActivity.kt" || x.Frames[2].Line != 42 || x.Frames[0].File != "" {
		t.Fatalf("exception %+v", x)
	}
	main := e.Threads[0].Frames
	if len(main) != 5 || main[0].Function != "syscall" || main[0].Module != "libc.so" || main[0].Address != "0x4e0e8" || *main[0].Image != 0 ||
		!main[1].InApp || main[1].Function != "" || *main[1].Image != 1 {
		t.Fatalf("main frames %+v", main)
	}
	if len(e.Images) != 2 || e.Images[1].ID != "aabbccdd11223344" || e.Images[0].Base != "0x0" {
		t.Fatalf("images %+v", e.Images)
	}
}

func msg(fields ...[]byte) []byte {
	var b []byte
	for _, f := range fields {
		b = append(b, f...)
	}
	return b
}

func str(n protowire.Number, s string) []byte {
	return protowire.AppendString(protowire.AppendTag(nil, n, protowire.BytesType), s)
}

func sub(n protowire.Number, m []byte) []byte {
	return protowire.AppendBytes(protowire.AppendTag(nil, n, protowire.BytesType), m)
}

func num(n protowire.Number, v uint64) []byte {
	return protowire.AppendVarint(protowire.AppendTag(nil, n, protowire.VarintType), v)
}

func TestApplyTombstone(t *testing.T) {
	frame := func(rel, pc uint64, fn, file, build string) []byte {
		return sub(thBacktrace, msg(num(bfRelPC, rel), num(bfPC, pc), str(bfFunction, fn), str(bfFile, file), str(bfBuildID, build)))
	}
	crashing := msg(num(thID, 7), str(thName, "RenderThread"),
		sub(3, msg(str(1, "x0"), num(2, 0xdead))),
		frame(0x1234, 0x7000001234, "", "/data/app/~~a/lib/arm64/libapp.so", "AABBCCDD00112233"),
		frame(0x50, 0x7100000050, "abort", "/apex/com.android.runtime/lib64/bionic/libc.so", "058e3ec9"))
	other := msg(num(thID, 1), str(thName, "main"), frame(0x10, 0x7100000010, "epoll_wait", "/apex/com.android.runtime/lib64/bionic/libc.so", "058e3ec9"))
	raw := msg(num(tsTid, 7),
		sub(tsSignal, msg(num(1, 11), str(sigName, "SIGSEGV"), str(sigCodeName, "SEGV_MAPERR"), num(sigHasFault, 1), num(sigFault, 0))),
		str(tsAbort, ""), sub(tsCauses, str(causeText, "null pointer dereference")),
		sub(tsThreads, msg(num(mapKey, 1), sub(mapValue, other))),
		sub(tsThreads, msg(num(mapKey, 7), sub(mapValue, crashing))),
		sub(17, msg(num(1, 0x7000000000), str(7, "/data/app/lib/arm64/libapp.so"))))
	e := &Error{Exceptions: []Exception{{Type: "NativeCrash", Message: "crash", Language: "native", Frames: []Frame{}}}}
	if err := ApplyReport(e, KindTombstone, raw); err != nil {
		t.Fatal(err)
	}
	x := e.Exceptions[0]
	if x.Type != "SIGSEGV" || x.Message != "SEGV_MAPERR, fault address 0x0, null pointer dereference" || len(x.Frames) != 2 {
		t.Fatalf("exception %+v", x)
	}
	f := x.Frames[0]
	if f.Address != "0x7000001234" || !f.InApp || f.Module != "libapp.so" || f.Image == nil {
		t.Fatalf("frame %+v", f)
	}
	if img := e.Images[*f.Image]; img.ID != "aabbccdd00112233" || img.Base != "0x7000000000" || len(e.Images) != 2 {
		t.Fatalf("images %+v", e.Images)
	}
	if len(e.Threads) != 2 || e.Threads[0].Failing || !e.Threads[1].Failing || e.Threads[1].Name != "RenderThread" {
		t.Fatalf("threads %+v", e.Threads)
	}
}

func TestApplyReportRefusesGarbage(t *testing.T) {
	for kind, raw := range map[string]string{KindANR: "nothing here", KindTombstone: "\xff\xff\xff"} {
		e := &Error{Exceptions: []Exception{{Type: "T", Language: "jvm", Frames: []Frame{}}}}
		if err := ApplyReport(e, kind, []byte(raw)); err == nil || e.Exceptions[0].Type != "T" {
			t.Errorf("%s: %v, %+v", kind, err, e)
		}
	}
}

func FuzzApplyReport(f *testing.F) {
	f.Add(KindANR, []byte(anrSample))
	f.Add(KindTombstone, msg(num(tsTid, 1), sub(tsThreads, msg(num(mapKey, 1), sub(mapValue, msg(num(thID, 1), str(thName, "main")))))))
	f.Fuzz(func(t *testing.T, kind string, raw []byte) {
		e := &Error{Exceptions: []Exception{{Type: "T", Language: "jvm", Frames: []Frame{}}}}
		if ApplyReport(e, kind, raw) != nil {
			return
		}
		if len(e.Threads) > 64 || len(e.Images) > 128 {
			t.Fatalf("%d threads, %d images", len(e.Threads), len(e.Images))
		}
		for _, th := range e.Threads {
			if len(th.Frames) > 50 {
				t.Fatalf("%d frames", len(th.Frames))
			}
		}
	})
}
