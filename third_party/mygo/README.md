# mygo (local fork)

This is mygo v0.10.0 with one upstream fix backported for Just Novel:
`ed32b0da darwin: post the bridge's messages and Page.Eval results without JavaScriptCore on older WebKit (#3141)`.

WebKit before 622 (Safari 26) converts script message bodies and
`callAsyncJavaScript` results with JavaScriptCore on the app's main thread.
Its collector thread then scans a Go goroutine stack and libpas aborts the
app with `Trace/BPT trap: 5`. The fix routes the bridge's messages and Eval
results around JavaScriptCore on those systems.

Drop this fork and remove the `replace` in `go.mod` once Just Novel moves to
a mygo release that includes that commit.
