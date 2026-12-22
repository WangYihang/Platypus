// Package errorfixture answers errors in each way that
// TestErrorsHaveOneWriter must see, one per function.
package errorfixture

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func JSON(c *gin.Context)   { c.JSON(http.StatusBadRequest, gin.H{"error": "x"}) }
func Abort(c *gin.Context)  { c.AbortWithStatusJSON(401, gin.H{"error": "x"}) }
func Text(c *gin.Context)   { c.String(http.StatusBadGateway, "x") }
func Status(c *gin.Context) { c.Status(http.StatusNotFound) }
func Bare(c *gin.Context)   { c.AbortWithStatus(http.StatusForbidden) }
func Data(c *gin.Context)   { c.Data(http.StatusConflict, "text/plain", nil) }
func Header(c *gin.Context) { c.Writer.WriteHeader(http.StatusGone) }
func Plain(c *gin.Context)  { http.Error(c.Writer, "x", http.StatusTeapot) }

// Unknown's status cannot be worked out here.
func Unknown(c *gin.Context, status int) { c.JSON(status, nil) }

// Good is no error.
func Good(c *gin.Context) { c.JSON(http.StatusCreated, nil) }
