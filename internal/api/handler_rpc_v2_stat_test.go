package api

import (
	"net/http"
	"testing"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestV2RPCStat_NoSuchFile(t *testing.T) {
	var answer string
	env := setupRPCAgent(t, "stat-agent", func(*v2pb.RpcRequest) *v2pb.RpcResponse {
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Stat{Stat: &v2pb.StatResponse{Error: answer}}}
	})
	for text, want := range map[string]int{
		"stat: lstat /x: no such file or directory":                                    http.StatusNotFound,
		`stat: GetFileAttributesEx C:\x: The system cannot find the file specified.`:   http.StatusNotFound,
		`stat: GetFileAttributesEx C:\x\y: The system cannot find the path specified.`: http.StatusNotFound,
		"stat: lstat /x: permission denied":                                            http.StatusBadGateway,
		"stat: lstat /no such file or directory/x: permission denied":                  http.StatusBadGateway,
	} {
		answer = text
		if rec := env.do(t, http.MethodGet, "/fs/stat?path=/x", nil); rec.StatusCode != want {
			t.Errorf("%s: %d, want %d", text, rec.StatusCode, want)
		}
	}
}
