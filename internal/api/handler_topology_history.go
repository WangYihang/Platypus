package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

type topologyHistory struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Networks are those of the hosts now, by host id, as far as known.
	Networks map[string]string `json:"networks"`
	// Links are the last one that each host had begun before from, and those that
	// began until to, by host and then by time.
	Links []pastLink `json:"links"`
	// Counts is set if more than 5000 links began: how many in each of 300 equal
	// parts of the time. Links has only those from before then; ask for less time.
	Counts []int `json:"counts,omitempty"`
	// Cut are the hosts that began more than 200 links in the time. Links has only
	// the newest 200 of each, and nothing of these hosts from before.
	Cut []string `json:"cut,omitempty"`
}

type pastLink struct {
	HostID string `json:"host_id"`
	// Way is how the host reached the server: directly, through the host via,
	// through another one that you do not see or that is gone, or unknown, for
	// links from before v2.4.0.
	Way string `json:"way" enums:"direct,host,another,unknown"`
	Via string `json:"via,omitempty"`
	// Why the agent made this link: it had started, the old link had ended or was
	// silent, or the new way was better. Absent if it did not say.
	Why   string `json:"why,omitempty" enums:"started,ended,silent,faster,slow,shorter,lighter,follow,direct"`
	Start string `json:"start"`
	End   string `json:"end,omitempty"`
	// EndedBy says how End is known: peer, the connection was closed; agent, it
	// said so later; notice, the server noticed a silence, up to a minute late;
	// server, the server stopped.
	EndedBy string `json:"ended_by,omitempty" enums:"peer,agent,notice,server"`
	// RTTMS is a round trip in milliseconds, at the end or soon after the start.
	RTTMS *int64 `json:"rtt_ms,omitempty"`
	// Better is what the agent measured of the way it left and of this one. Absent
	// if its link before had failed, and from older agents.
	Better *pastBetter `json:"better,omitempty"`
}

// pastBetter compares two ways, each to the server and back.
type pastBetter struct {
	WasRTTMS int64 `json:"was_rtt_ms"`
	RTTMS    int64 `json:"rtt_ms"`
	// How many connections the busiest host on the way carried; 0 without one.
	WasLoad int64 `json:"was_load"`
	Load    int64 `json:"load"`
}

// GetHistory handles GET /api/v1/projects/:pid/topology/history.
//
// @Summary     Get how a project's hosts were connected
// @Description The links of the hosts in a time, with the way that each took. Needs
// @Description hosts:read.
// @ID          topology_history
// @Tags        topology
// @Produce     json
// @Param       pid  path  string true  "Project ID"
// @Param       from query string false "RFC3339; default: a day before to"
// @Param       to   query string false "RFC3339; default: now. At most 400 days after from"
// @Success     200 {object} topologyHistory
// @Failure     400 {object} errorJSON
// @Failure     403 {object} deniedJSON "missing hosts:read"
// @Failure     404 {object} errorJSON "no such project"
// @Security    BearerAuth
// @Router      /api/v1/projects/{pid}/topology/history [get]
func (h *TopologyHandler) GetHistory(c *gin.Context) {
	to := time.Now().UTC()
	if s := c.Query("to"); s != "" {
		t, err := parseTimeFlexible(s)
		if err != nil {
			badRequest(c, "to: %s", err)
			return
		}
		to = t
	}
	from := to.Add(-24 * time.Hour)
	if s := c.Query("from"); s != "" {
		t, err := parseTimeFlexible(s)
		if err != nil {
			badRequest(c, "from: %s", err)
			return
		}
		from = t
	}
	out := topologyHistory{From: from.Format(time.RFC3339Nano), To: to.Format(time.RFC3339Nano), Networks: map[string]string{}, Links: []pastLink{}}
	if h.ops == nil {
		c.JSON(http.StatusOK, out)
		return
	}
	res, err := h.ops.TopologyHistory.Do(c.Request.Context(), restCaller(c), &operations.TopologyHistoryRequest{Project: c.Param("pid"), From: from, To: to})
	if err != nil {
		writeError(c, err)
		return
	}
	out.Networks, out.Counts, out.Cut = res.Networks, res.Counts, res.Cut
	for _, l := range res.Links {
		out.Links = append(out.Links, pastLinkOf(l))
	}
	writeInventoryJSON(c, out)
}

func pastLinkOf(l operations.PastLink) pastLink {
	p := pastLink{HostID: l.HostID, Way: "direct", Why: l.Why, Start: l.Start.UTC().Format(time.RFC3339Nano), EndedBy: l.EndedBy, RTTMS: l.RTTMS}
	if l.Better != nil {
		p.Better = (*pastBetter)(l.Better)
	}
	switch {
	case l.ThroughAnother:
		p.Way = "another"
	case l.Via == nil:
		p.Way = "unknown"
	case *l.Via != "":
		p.Way, p.Via = "host", *l.Via
	}
	if l.End != nil {
		p.End = l.End.UTC().Format(time.RFC3339Nano)
	}
	return p
}
