package api

import (
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/operations"
)

// This file is for the routes of an edition, whose code is in another module
// (server.Edition).

// Operations is a service with what every operation needs, for
// operations.Define. It has no way to the hosts.
func (r *RBAC) Operations() *operations.Service { return operations.New(r.deps(nil)) }

// CallerOf is who made the request, for operations.Op.Do.
func CallerOf(c *gin.Context) *operations.Caller { return restCaller(c) }

// WriteError answers with the error of an operation.
func WriteError(c *gin.Context, err error) { writeError(c, err) }
