package handlers

import (
	"errors"
	"log"
	"os"
	"strings"

	"fb-multipage-crm/internal/inboxrev"
	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const agentRuntimeID = 1

func envAgentFlag(name string) bool {
	s := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	return s == "true" || s == "1"
}

// The previous flags are initial defaults until an admin saves the switchboard.
// An independent optional emergency stop remains available to the operator.
func defaultAgentRuntime() models.AgentRuntimeSetting {
	p := envAgentFlag("PAGEPILOT_AGENT_ENABLED")
	s := envAgentFlag("PAGEPILOT_SALES_AGENT_ENABLED")
	return models.AgentRuntimeSetting{
		ID: agentRuntimeID, ProductEnabled: p, SalesEnabled: s,
		PublishEnabled: p && envAgentFlag("PAGEPILOT_AGENT_PUBLISH_ENABLED"),
		SendEnabled:    s && envAgentFlag("PAGEPILOT_SALES_AGENT_SEND_ENABLED"),
	}
}

func readAgentRuntime(db *gorm.DB) (models.AgentRuntimeSetting, error) {
	if db == nil {
		return models.AgentRuntimeSetting{}, errors.New("runtime database unavailable")
	}
	var state models.AgentRuntimeSetting
	q := db.Where("id = ?", agentRuntimeID).Limit(1).Find(&state)
	if q.Error != nil {
		return state, q.Error
	}
	if q.RowsAffected == 0 {
		return defaultAgentRuntime(), nil
	}
	return state, nil
}

func agentFlag(db *gorm.DB, name string) bool {
	if envAgentFlag("PAGEPILOT_AGENTS_EMERGENCY_STOP") {
		return false
	}
	state, err := readAgentRuntime(db)
	if err != nil {
		return false // no guessing or unsafe fallback on database failure
	}
	switch name {
	case "PAGEPILOT_AGENT_ENABLED":
		return state.ProductEnabled
	case "PAGEPILOT_AGENT_PUBLISH_ENABLED":
		return state.ProductEnabled && state.PublishEnabled
	case "PAGEPILOT_SALES_AGENT_ENABLED":
		return state.SalesEnabled
	case "PAGEPILOT_SALES_AGENT_SEND_ENABLED":
		return state.SalesEnabled && state.SendEnabled
	default:
		return false
	}
}

// AgentRuntimeHandler exposes only switches. Existing AI provider configuration,
// workspace opt-in, permissions and approval checks remain independent.
type AgentRuntimeHandler struct {
	DB      *gorm.DB
	Product *AgentHandler
	Sales   *SalesAgentHandler
	ready   bool
}

func NewAgentRuntimeHandler(db *gorm.DB) *AgentRuntimeHandler {
	h := &AgentRuntimeHandler{DB: db}
	if err := db.AutoMigrate(&models.AgentRuntimeSetting{}); err != nil {
		log.Print("[agent-runtime] migration failed; disabled")
		return h
	}
	h.ready = true
	return h
}

// Do not allow a cached role or "view as customer" session to change system-wide
// settings. The route also uses JWT + Tenancy + AdminOnly.
func (h *AgentRuntimeHandler) authorized(c *gin.Context) bool {
	var user models.User
	if h.DB == nil || agentActor(c) <= 0 || strings.TrimSpace(c.GetHeader("X-Workspace")) != "" ||
		h.DB.Where("id = ? AND is_active = TRUE AND system_role = ?", agentActor(c), models.RoleAdmin).First(&user).Error != nil {
		agentFail(c, ae(403, "admin_only"))
		return false
	}
	if !h.ready {
		agentFail(c, ae(503, "agent_runtime_unavailable"))
		return false
	}
	return true
}

func (h *AgentRuntimeHandler) response(c *gin.Context, state models.AgentRuntimeSetting) {
	c.JSON(200, gin.H{
		"settings": state, "product_ready": h.Product != nil && h.Product.ready,
		"sales_ready":    h.Sales != nil && h.Sales.ready,
		"emergency_stop": envAgentFlag("PAGEPILOT_AGENTS_EMERGENCY_STOP"),
	})
}

func (h *AgentRuntimeHandler) Get(c *gin.Context) {
	if !h.authorized(c) {
		return
	}
	state, err := readAgentRuntime(h.DB)
	if err != nil {
		agentFail(c, ae(503, "agent_runtime_unavailable"))
		return
	}
	h.response(c, state)
}

func (h *AgentRuntimeHandler) Save(c *gin.Context) {
	if !h.authorized(c) {
		return
	}
	var req struct {
		Revision       *uint `json:"revision"`
		ProductEnabled *bool `json:"product_enabled"`
		PublishEnabled *bool `json:"publish_enabled"`
		SalesEnabled   *bool `json:"sales_enabled"`
		SendEnabled    *bool `json:"send_enabled"`
		ConfirmLive    bool  `json:"confirm_live"`
	}
	if !agentBody(c, &req) {
		return
	}
	if req.Revision == nil || req.ProductEnabled == nil || req.PublishEnabled == nil || req.SalesEnabled == nil || req.SendEnabled == nil ||
		(*req.PublishEnabled && !*req.ProductEnabled) || (*req.SendEnabled && !*req.SalesEnabled) {
		agentFail(c, ae(400, "invalid_input"))
		return
	}
	if envAgentFlag("PAGEPILOT_AGENTS_EMERGENCY_STOP") {
		agentFail(c, ae(409, "agent_emergency_stop"))
		return
	}
	if (*req.ProductEnabled && (h.Product == nil || !h.Product.ready)) || (*req.SalesEnabled && (h.Sales == nil || !h.Sales.ready)) {
		agentFail(c, ae(503, "agent_runtime_unavailable"))
		return
	}
	var state models.AgentRuntimeSetting
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		// Recheck the live admin role inside this transaction.
		var actor models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND is_active = TRUE AND system_role = ?", agentActor(c), models.RoleAdmin).First(&actor).Error; err != nil {
			return ae(403, "admin_only")
		}
		initial := defaultAgentRuntime()
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&initial).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", agentRuntimeID).First(&state).Error; err != nil {
			return err
		}
		if state.Revision != *req.Revision {
			return ae(409, "conflict")
		}
		if ((!state.PublishEnabled && *req.PublishEnabled) || (!state.SendEnabled && *req.SendEnabled)) && !req.ConfirmLive {
			return ae(400, "agent_confirm_live")
		}
		state.ProductEnabled = *req.ProductEnabled
		state.PublishEnabled = *req.PublishEnabled
		state.SalesEnabled = *req.SalesEnabled
		state.SendEnabled = *req.SendEnabled
		state.Revision++
		state.UpdatedBy = actor.ID
		return tx.Save(&state).Error
	})
	if err != nil {
		agentFail(c, err)
		return
	}
	// No restart necessary. Keep the original idle (Neon) behavior.
	if h.Product != nil && h.Product.wake != nil {
		h.Product.wake.Wake()
		h.Product.wakeWorkflow()
	}
	if h.Sales != nil && h.Sales.wake != nil {
		h.Sales.wake.Wake()
	}
	schedulerWake.Wake()
	inboxrev.Bump()
	h.response(c, state)
}
