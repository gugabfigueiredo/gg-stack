# Failures by kind

*Valid.*

- **Problem.** A caller has to react to why a request was refused, and all it gets is text, or nothing when the answer wasn't in the API's format.
- **Fits** any API whose callers do more than give up. When nobody looks at the reason, the status and body in the error are enough.
- **Costs** a type that callers come to depend on.

**One type for every refusal, with the API's own status, code, message and wait.** A body that can't be read is still an error worth reading: a proxy in front of the API answers in its own format.
[httpclient/apierror/apierror.go:27](../httpclient/apierror/apierror.go#L27)
```go
type Error struct {
	Status  int
	Code    string
	Message string
	Wait    time.Duration
	Kind    error
}
```
