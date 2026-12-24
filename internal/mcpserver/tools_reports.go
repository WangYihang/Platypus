package mcpserver

import (
	"bytes"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/hostreport"
	"github.com/WangYihang/Platypus/internal/operations"
)

// reportView says what is in the PDF. Its data stays in the file, where it
// is not cut to a model's context.
type reportView struct {
	ReportID        string                     `json:"report_id"`
	HostID          string                     `json:"host_id"`
	Hostname        string                     `json:"hostname"`
	GeneratedAtUnix int64                      `json:"generated_at_unix"`
	GeneratedBy     string                     `json:"generated_by"`
	Sections        []operations.ReportSection `json:"sections" jsonschema:"The sections, whether each is in the file, and if not why."`
}

func viewReport(q *operations.StoredHostReportRequest, r *operations.HostReport) *reportView {
	out := &reportView{
		ReportID: q.ID, HostID: r.Host.ID, Hostname: r.Host.Hostname,
		GeneratedAtUnix: r.GeneratedAtUnix, GeneratedBy: r.GeneratedBy, Sections: r.Sections,
	}
	for i := range out.Sections {
		out.Sections[i].NoteTexts = nil // for the web UI
	}
	return out
}

func reportPDF(q *operations.StoredHostReportRequest, r *operations.HostReport) (*mcp.ResourceContents, error) {
	lang, ok := hostreport.ParseLanguage(q.Language)
	if !ok {
		return nil, operations.Errorf(apierror.CodeInvalidArgument, "lang must be en-US or zh-CN")
	}
	var file bytes.Buffer
	if err := hostreport.WritePDF(&file, r, lang); err != nil {
		return nil, err
	}
	return &mcp.ResourceContents{
		URI: "platypus://hosts/" + r.Host.ID + "/reports/" + q.ID + ".pdf", MIMEType: "application/pdf", Blob: file.Bytes(),
	}, nil
}

// reportTools read the stored reports. Making and deleting them is for people.
func reportTools(ops *operations.Service) []Tool {
	return []Tool{
		toolFor(ops.ListHostReports,
			"List the stored reports on a host, the newest first: who made each and when, and its sections. Paginated: pass next_cursor back as cursor."+untrusted,
			func(_ *operations.ListHostReportsRequest, r *operations.HostReportsPage) string {
				return fmt.Sprintf("%d of %d reports%s", len(r.Reports), r.Total, more(r.NextCursor))
			}),
		toolWithFile(ops.GetHostReport,
			"Get a stored report on a host as a PDF file, to give to a person, and the list of its sections. For questions about the host use the other tools: they are current and shorter. "+
				"Sections that you may not read are not in it, nor are those with commands or values of variables unless the server runs with --mcp-allow-secret-values."+untrusted,
			viewReport,
			func(_ *operations.StoredHostReportRequest, r *reportView) string {
				in := 0
				for _, s := range r.Sections {
					if s.State == operations.ReportIncluded {
						in++
					}
				}
				return fmt.Sprintf("report on %s of %d as PDF, with %d of %d sections", r.Hostname, r.GeneratedAtUnix, in, len(r.Sections))
			},
			reportPDF),
	}
}
