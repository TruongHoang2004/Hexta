package controller

import (
	"strconv"

	"github.com/TruongHoang2004/Hexta/services/publishing/common"
	"github.com/gin-gonic/gin"
)

// salesScope returns the :tenantID of the route and the authenticated user ("" when there is none).
func salesScope(c *gin.Context) (string, string) {
	info, ok := common.GetAuthInfo(c.Request.Context())
	if !ok {
		return c.Param("tenantID"), ""
	}
	return c.Param("tenantID"), info.UserID
}

// salesPage reads the bounded page and size query parameters.
func salesPage(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.Query("page"))
	size, _ := strconv.Atoi(c.Query("size"))
	if page < 1 {
		page = 1
	}
	if page > 100000 {
		page = 100000
	}
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	return page, size
}
