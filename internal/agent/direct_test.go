package agent

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Of the computer's wish only the offset counts; the rest is from the server.
func TestDirectHeader(t *testing.T) {
	read := &v2pb.DirectRequest{Allowed: &v2pb.DirectRequest_Read{Read: &v2pb.FileReadRequest{Path: "/f"}}}
	upload := &v2pb.DirectRequest{Allowed: &v2pb.DirectRequest_UploadId{UploadId: "u"}, User: "deploy", SignedIn: true}
	of := &v2pb.StreamHeader{Type: v2pb.StreamType_STREAM_TYPE_DIRECT, CorrelationId: "c", Metadata: []byte("x")}

	hdr, err := (&directHost{hdr: of, req: read}).header(7)
	var r v2pb.FileReadRequest
	if err != nil || proto.Unmarshal(hdr.GetMetadata(), &r) != nil || hdr.GetType() != v2pb.StreamType_STREAM_TYPE_FILE_READ ||
		hdr.GetCorrelationId() != "c" || r.GetPath() != "/f" || r.GetOffset() != 7 || r.GetLength() != 0 {
		t.Errorf("read: %v %v, %v", hdr, &r, err)
	}

	hdr, err = (&directHost{hdr: of, req: upload}).header(8)
	var as v2pb.AsUserRequest
	var u v2pb.FileUploadRequest
	if err != nil || proto.Unmarshal(hdr.GetMetadata(), &as) != nil || proto.Unmarshal(as.GetMetadata(), &u) != nil ||
		hdr.GetType() != v2pb.StreamType_STREAM_TYPE_AS_USER || as.GetUser() != "deploy" || !as.GetSignedIn() || as.GetType() != v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD ||
		u.GetUploadId() != "u" || u.GetPart().GetOffset() != 8 {
		t.Errorf("upload: %v %v %v, %v", hdr, &as, &u, err)
	}

	if _, err := (&directHost{hdr: of, req: &v2pb.DirectRequest{}}).header(0); err == nil {
		t.Error("nothing is allowed, and yet there is a header")
	}
}

// With --no-direct the agent refuses the order.
func TestServeLinkNoDirect(t *testing.T) {
	server, agentSess := pairedAgentSessions(t)
	go func() { _ = ServeLink(t.Context(), agentSess, AgentHandlerDeps{}) }()
	s, err := server.OpenContext(t.Context(), v2pb.StreamType_STREAM_TYPE_DIRECT, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	var r v2pb.DirectReport
	if err := link.ReadFrame(s, &r); err != nil || r.GetCode() != "unsupported_type" {
		t.Errorf("%v, %v", &r, err)
	}
}
