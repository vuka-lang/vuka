// Package twin is full vuka's half of embed's click twins
// (embed/clicktwin_test.go): pages written as a full vuka app writes them,
// each .vuka.html beside the Go the compiler makes of it, which the embedded
// half serves from the same markup. TestTwinsAreTheCompilersOutput holds the
// Go to the compiler's; after a change to a page, or to the compiler, write
// it again from embed/ with this checkout's vuka command:
//
//	go build -C ../cmd/vuka -o /tmp/vuka . && GOFLAGS=-mod=mod /tmp/vuka gen -inplace ./internal/twin
//
// (-mod=mod lets the command's go list add go.sum lines: drop them after.)
package twin
