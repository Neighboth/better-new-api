package controller

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func ListMyTicketTemplates(c *gin.Context) {
	adminId := c.GetInt("id")
	items, err := model.ListTicketReplyTemplates(adminId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func CreateMyTicketTemplate(c *gin.Context) {
	adminId := c.GetInt("id")
	var req struct {
		Title   string `json:"title"`
		Content string `json:"content"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "Invalid request payload")
		return
	}
	tpl, err := model.CreateTicketReplyTemplate(adminId, req.Title, req.Content)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": tpl})
}

func UpdateMyTicketTemplate(c *gin.Context) {
	adminId := c.GetInt("id")
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "Invalid template ID")
		return
	}
	var req struct {
		Title   string `json:"title"`
		Content string `json:"content"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "Invalid request payload")
		return
	}
	tpl, err := model.UpdateTicketReplyTemplate(adminId, id, req.Title, req.Content)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": tpl})
}

func DeleteMyTicketTemplate(c *gin.Context) {
	adminId := c.GetInt("id")
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "Invalid template ID")
		return
	}
	if err := model.DeleteTicketReplyTemplate(adminId, id); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
