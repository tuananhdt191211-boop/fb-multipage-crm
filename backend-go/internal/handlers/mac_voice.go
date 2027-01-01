package handlers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Only a revocable digest survives restarts. The speech queue is intentionally
// process-local: no durable script copies or retries after a lost connection.
type macVoiceDevice struct {
	WorkspaceID uint   `gorm:"primaryKey;autoIncrement:false"`
	Digest      string `gorm:"uniqueIndex;size:64"`
}
type macVoiceTask struct {
	ID       string `json:"id"`
	Input    string `json:"input"`
	Voice    string `json:"voice"`
	Language string `json:"language"`
	response chan []byte
}
type macVoiceLink struct {
	digest string
	last   time.Time
	jobs   chan *macVoiceTask
	active *macVoiceTask
	closed chan struct{}
}

var macAuth sync.RWMutex
var macLinks = struct {
	sync.Mutex
	rows map[uint]*macVoiceLink
}{rows: make(map[uint]*macVoiceLink)}

func macOnline(ws uint) bool {
	macLinks.Lock()
	defer macLinks.Unlock()
	link := macLinks.rows[ws]
	return link != nil && (link.active != nil || time.Since(link.last) < 35*time.Second)
}
func macID() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
func macDigest(token string) string {
	d := sha256.Sum256([]byte(token))
	return hex.EncodeToString(d[:])
}
func (h *SocialVideoHandler) MacPair(c *gin.Context) {
	if !h.allowed(c) {
		return
	}
	ws := agentWS(c)
	c.Header("Cache-Control", "no-store")
	macAuth.Lock()
	defer macAuth.Unlock()
	token := ""
	var err error
	if c.Request.Method == http.MethodDelete {
		err = h.DB.Delete(&macVoiceDevice{}, "workspace_id=?", ws).Error
	} else {
		token = macID()
		err = h.DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "workspace_id"}}, DoUpdates: clause.AssignmentColumns([]string{"digest"})}).Create(&macVoiceDevice{WorkspaceID: ws, Digest: macDigest(token)}).Error
	}
	if err != nil {
		c.Status(503)
		return
	}
	macLinks.Lock()
	defer macLinks.Unlock()
	if old := macLinks.rows[ws]; old != nil {
		close(old.closed)
		delete(macLinks.rows, ws)
	}
	c.JSON(200, gin.H{"token": token})
}

func (h *SocialVideoHandler) MacExchange(c *gin.Context) {
	auth := c.GetHeader("Authorization")
	if len(auth) != 71 || !strings.HasPrefix(auth, "Bearer ") {
		c.Status(401)
		return
	}
	c.Header("Cache-Control", "no-store")
	var device macVoiceDevice
	// Recheck under the same lock as revocation, before leasing any text.
	macAuth.RLock()
	if err := h.DB.WithContext(c.Request.Context()).Where("digest=?", macDigest(auth[7:])).First(&device).Error; err != nil {
		macAuth.RUnlock()
		// The worker quits on 401, so only a missing token may return it. Database outages are retryable.
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.Status(401)
		} else {
			c.Status(503)
		}
		return
	}
	macLinks.Lock()
	macAuth.RUnlock()
	ws := device.WorkspaceID
	link := macLinks.rows[ws]
	if link == nil {
		link = &macVoiceLink{digest: device.Digest, jobs: make(chan *macVoiceTask), closed: make(chan struct{})}
		macLinks.rows[ws] = link
	}
	if link.digest != device.Digest {
		macLinks.Unlock()
		c.Status(401)
		return
	}
	if id := c.Param("id"); id != "" {
		task := link.active
		macLinks.Unlock()
		if task == nil || task.ID != id {
			c.Status(409)
			return
		}
		audio, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 10<<20))
		if err != nil {
			c.Status(413)
			return
		}
		macLinks.Lock()
		defer macLinks.Unlock()
		if macLinks.rows[ws] != link || link.active != task {
			c.Status(409)
			return
		}
		link.last = time.Now()
		select {
		case task.response <- audio:
			c.Status(204)
		default:
			c.Status(409)
		}
		return
	}
	link.last = time.Now()
	macLinks.Unlock()
	select {
	case <-c.Request.Context().Done():
		return
	case <-link.closed:
		c.Status(401)
	case <-time.After(20 * time.Second):
		c.Status(204)
	case task := <-link.jobs:
		macLinks.Lock()
		valid := macLinks.rows[ws] == link && link.active == task
		macLinks.Unlock()
		if !valid {
			c.Status(409)
			return
		}
		c.JSON(200, task)
	}
}
func requestMac(ctx context.Context, ws uint, text, lang, voice string) ([]byte, error) {
	unavailable := errors.New("Mac voice unavailable")
	if !macOnline(ws) || studioNames[lang] == "" || !isMacVoice(voice) {
		return nil, unavailable
	}
	task := &macVoiceTask{ID: macID(), Input: text, Language: lang, Voice: strings.TrimPrefix(voice, "mac-"), response: make(chan []byte, 1)}
	macLinks.Lock()
	link := macLinks.rows[ws]
	if link == nil || link.active != nil {
		macLinks.Unlock()
		return nil, unavailable
	}
	link.active = task
	macLinks.Unlock()
	defer func() { macLinks.Lock(); link.active = nil; macLinks.Unlock() }()
	select {
	case link.jobs <- task:
	case <-link.closed:
		return nil, unavailable
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(8 * time.Second):
		return nil, unavailable
	}
	select {
	case data := <-task.response:
		if len(data) == 0 {
			return nil, unavailable
		}
		return data, nil
	case <-link.closed:
		return nil, unavailable
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func isMacVoice(v string) bool { return v == "mac-male" || v == "mac-female" }
