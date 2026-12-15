package mihomo

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"mihombreng/internal/domain"
	"mihombreng/pkg/config"
	"mihombreng/pkg/logger"
	"mihombreng/pkg/safepath"
	"mihombreng/pkg/ssrfguard"

	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
)

type MihomoFilesHandler struct {
	mihomoService domain.MihomoService
	appConfig     *config.Config
	configPath    string
}

func NewMihomoFilesHandler(mihomoService domain.MihomoService, appConfig *config.Config, configPath string) *MihomoFilesHandler {
	return &MihomoFilesHandler{
		mihomoService: mihomoService,
		appConfig:     appConfig,
		configPath:    configPath,
	}
}

func (h *MihomoFilesHandler) validateDir(dirName string) bool {
	return dirName == "configs" || dirName == "proxy_providers" || dirName == "rule_providers"
}

func isYAMLFile(name string) bool {
	ext := filepath.Ext(name)
	return ext == ".yaml" || ext == ".yml"
}

func isSupportedReadFile(name string) bool {
	ext := filepath.Ext(name)
	return ext == ".yaml" || ext == ".yml" || ext == ".md"
}

var (
	lineColRegex = regexp.MustCompile(`(?i)(?:line|Line)\s+(\d+)(?:,\s+column\s+(\d+))?`)
)

var (
	providerErrorsMu sync.RWMutex
	providerErrors   = make(map[string]string)
)

func parseErrorLineCol(errStr string) (int, int) {
	matches := lineColRegex.FindStringSubmatch(errStr)
	if len(matches) < 2 {
		return 0, 0
	}

	line, _ := strconv.Atoi(matches[1])
	col := 0
	if len(matches) > 2 && matches[2] != "" {
		col, _ = strconv.Atoi(matches[2])
	}
	return line, col
}

type ConfigValidationIssue struct {
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
	Level   string `json:"level"`
	Source  string `json:"source"`
	Message string `json:"message"`
}

type ConfigValidationResponse struct {
	Valid        bool                    `json:"valid"`
	Summary      string                  `json:"summary"`
	Issues       []ConfigValidationIssue `json:"issues"`
	CheckedWith  []string                `json:"checked_with"`
	NormalizedTo string                  `json:"normalized_to,omitempty"`
}

// GetFiles godoc
// @Summary Get files from directory
// @Description Get list of all files in the specified directory
// @Tags Mihomo files
// @Produce json
// @Param dir path string true "Directory name (configs, proxy_providers, rule_providers)"
// @Success 200 {array} string "List of files"
// @Failure 400 {object} map[string]string "Error message"
// @Failure 500 {object} map[string]string "Error message"
// @Router /mihomo/{dir} [get]
func (h *MihomoFilesHandler) GetFiles(c *gin.Context) {
	dirName := c.Param("dir")

	if !h.validateDir(dirName) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid directory"})
		return
	}

	dirPath := filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName)
	files, err := os.ReadDir(dirPath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var fileNames []string
	for _, file := range files {
		if !file.IsDir() {
			fileNames = append(fileNames, file.Name())
		}
	}

	providerErrorsMu.RLock()
	errorsCopy := make(map[string]string)
	for k, v := range providerErrors {
		errorsCopy[k] = v
	}
	providerErrorsMu.RUnlock()

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    fileNames,
		"errors":  errorsCopy,
	})
}

// GetFileContent godoc
// @Summary Get file content
// @Description Get the content of a specific file
// @Tags Mihomo files
// @Produce json
// @Param dir path string true "Directory name (configs, proxy_providers, rule_providers)"
// @Param filename path string true "Filename of the file"
// @Success 200 {object} map[string]string "File content"
// @Failure 400 {object} map[string]string "Error message"
// @Failure 500 {object} map[string]string "Error message"
// @Router /mihomo/{dir}/{filename} [get]
func (h *MihomoFilesHandler) GetFileContent(c *gin.Context) {
	dirName := c.Param("dir")
	filename := c.Param("filename")

	if !h.validateDir(dirName) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid directory"})
		return
	}

	if !isSupportedReadFile(filename) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "only yaml and md files are allowed"})
		return
	}

	filePath := filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName, filename)

	if !isPathSafe(filePath, filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid filename"})
		return
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"content": string(data)}})
}

// CreateFile godoc
// @Summary Create a new file
// @Description Create a new file with the specified content
// @Tags Mihomo files
// @Accept json
// @Produce json
// @Param dir path string true "Directory name (configs, proxy_providers, rule_providers)"
// @Param request body map[string]string true "Filename and content"
// @Success 201 {object} map[string]string "Success message"
// @Failure 400 {object} map[string]string "Error message"
// @Failure 500 {object} map[string]string "Error message"
// @Router /mihomo/{dir} [post]
func (h *MihomoFilesHandler) CreateFile(c *gin.Context) {
	dirName := c.Param("dir")

	if !h.validateDir(dirName) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid directory"})
		return
	}

	var req struct {
		Filename string `json:"filename" binding:"required"`
		Content  string `json:"content"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if !isYAMLFile(req.Filename) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "only yaml files are allowed"})
		return
	}

	filePath := filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName, req.Filename)

	if !isPathSafe(filePath, filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid filename"})
		return
	}

	if _, err := os.Stat(filePath); err == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "file already exists"})
		return
	}

	err := os.WriteFile(filePath, []byte(req.Content), 0600)
	if err == nil {
		err = os.Chmod(filePath, 0600)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"message": "File created successfully"})
}

// UpdateFile godoc
// @Summary Update a file
// @Description Update the content of an existing file
// @Tags Mihomo files
// @Accept json
// @Produce json
// @Param dir path string true "Directory name (configs, proxy_providers, rule_providers)"
// @Param filename path string true "Filename of the file"
// @Param request body map[string]string true "New content"
// @Success 200 {object} map[string]string "Success message"
// @Failure 400 {object} map[string]string "Error message"
// @Failure 500 {object} map[string]string "Error message"
// @Router /mihomo/{dir}/{filename} [put]
func (h *MihomoFilesHandler) UpdateFile(c *gin.Context) {
	dirName := c.Param("dir")
	filename := c.Param("filename")

	if !h.validateDir(dirName) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid directory"})
		return
	}

	if !isYAMLFile(filename) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "only yaml files are allowed"})
		return
	}

	var req struct {
		Content string `json:"content" binding:"required"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	filePath := filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName, filename)

	if !isPathSafe(filePath, filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid filename"})
		return
	}

	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{"error": "file does not exist"})
		return
	}

	err := os.WriteFile(filePath, []byte(req.Content), 0600)
	if err == nil {
		err = os.Chmod(filePath, 0600)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	if h.appConfig.Mihomo.AutoRestart && h.mihomoService.GetStatus() == "running" &&
		(dirName == "configs" && filePath == h.appConfig.Mihomo.ConfigPath) {
		if err := h.mihomoService.Restart(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "file updated but failed to restart mihomo: " + err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "File updated and mihomo restarted successfully"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "File updated successfully"})
}

// ValidateConfig godoc
// @Summary Validate Mihomo config content
// @Description Validate config content with YAML parser and Mihomo binary when available
// @Tags Mihomo files
// @Accept json
// @Produce json
// @Param request body map[string]string true "Config content and optional filename"
// @Success 200 {object} ConfigValidationResponse
// @Failure 400 {object} map[string]string "Error message"
// @Router /mihomo/configs/validate [post]
func (h *MihomoFilesHandler) ValidateConfig(c *gin.Context) {
	var req struct {
		Filename string `json:"filename"`
		Content  string `json:"content" binding:"required"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	filename := req.Filename
	if strings.TrimSpace(filename) == "" {
		filename = filepath.Base(h.appConfig.Mihomo.ConfigPath)
	}
	if !isYAMLFile(filename) {
		filename = filename + ".yaml"
	}

	result := ConfigValidationResponse{
		Valid:        true,
		Summary:      "Config is valid",
		Issues:       make([]ConfigValidationIssue, 0),
		CheckedWith:  []string{"yaml-parser"},
		NormalizedTo: filename,
	}

	decoder := yaml.NewDecoder(bytes.NewReader([]byte(req.Content)))
	decoder.KnownFields(false)
	var parsed any
	if err := decoder.Decode(&parsed); err != nil {
		result.Valid = false
		result.Summary = "YAML syntax error"
		errStr := err.Error()
		ln, col := parseErrorLineCol(errStr)
		result.Issues = append(result.Issues, ConfigValidationIssue{
			Level:   "error",
			Source:  "yaml",
			Message: errStr,
			Line:    ln,
			Column:  col,
		})
		c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
		return
	}

	corePath := strings.TrimSpace(h.appConfig.Mihomo.CorePath)
	if corePath == "" {
		result.Summary = "YAML syntax valid; Mihomo binary not configured for semantic validation"
		result.Issues = append(result.Issues, ConfigValidationIssue{
			Level:   "warning",
			Source:  "mihomo",
			Message: "Mihomo core path is empty; skipped runtime semantic validation",
		})
		c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
		return
	}

	if _, err := os.Stat(corePath); err != nil {
		result.Summary = "YAML syntax valid; Mihomo binary unavailable for semantic validation"
		result.Issues = append(result.Issues, ConfigValidationIssue{
			Level:   "warning",
			Source:  "mihomo",
			Message: "Mihomo core binary not found at configured path",
		})
		c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
		return
	}

	tmpDir, err := os.MkdirTemp("", "mihombreng-validate-*")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create temp directory"})
		return
	}
	defer os.RemoveAll(tmpDir)

	tmpFile := filepath.Join(tmpDir, filepath.Base(filename))
	if err := os.WriteFile(tmpFile, []byte(req.Content), 0600); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to write temp config"})
		return
	}

	cmd := exec.Command(corePath, "-t", "-d", h.appConfig.Mihomo.WorkingDir, "-f", tmpFile)
	output, err := cmd.CombinedOutput()
	result.CheckedWith = append(result.CheckedWith, "mihomo-core")
	trimmedOutput := strings.TrimSpace(string(output))
	if err != nil {
		result.Valid = false
		result.Summary = "Mihomo semantic validation failed"
		msg := trimmedOutput
		if msg == "" {
			msg = err.Error()
		}
		ln, col := parseErrorLineCol(msg)
		result.Issues = append(result.Issues, ConfigValidationIssue{
			Level:   "error",
			Source:  "mihomo",
			Message: msg,
			Line:    ln,
			Column:  col,
		})
		c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
		return
	}

	if trimmedOutput != "" {
		result.Issues = append(result.Issues, ConfigValidationIssue{
			Level:   "info",
			Source:  "mihomo",
			Message: trimmedOutput,
		})
		result.Summary = "Config validated successfully"
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}

// DeleteFile godoc
// @Summary Delete a file
// @Description Delete an existing file
// @Tags Mihomo files
// @Produce json
// @Param dir path string true "Directory name (configs, proxy_providers, rule_providers)"
// @Param filename path string true "Filename of the file to delete"
// @Success 200 {object} map[string]string "Success message"
// @Failure 400 {object} map[string]string "Error message"
// @Failure 500 {object} map[string]string "Error message"
// @Router /mihomo/{dir}/{filename} [delete]
func (h *MihomoFilesHandler) DeleteFile(c *gin.Context) {
	dirName := c.Param("dir")
	filename := c.Param("filename")

	if !h.validateDir(dirName) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid directory"})
		return
	}

	if !isYAMLFile(filename) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "only yaml files are allowed"})
		return
	}

	filePath := filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName, filename)

	if !isPathSafe(filePath, filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid filename"})
		return
	}

	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{"error": "file does not exist"})
		return
	}

	if dirName == "configs" && filePath == h.appConfig.Mihomo.ConfigPath {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cannot delete active config file"})
		return
	}

	err := os.Remove(filePath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "File deleted successfully"})
}

// RenameFile godoc
// @Summary Rename a file
// @Description Rename an existing file
// @Tags Mihomo files
// @Accept json
// @Produce json
// @Param dir path string true "Directory name (configs, proxy_providers, rule_providers)"
// @Param filename path string true "Current filename of the file"
// @Param request body map[string]string true "New filename"
// @Success 200 {object} map[string]string "Success message"
// @Failure 400 {object} map[string]string "Error message"
// @Failure 500 {object} map[string]string "Error message"
// @Router /mihomo/{dir}/{filename}/rename [put]
func (h *MihomoFilesHandler) RenameFile(c *gin.Context) {
	dirName := c.Param("dir")
	filename := c.Param("filename")

	if !h.validateDir(dirName) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid directory"})
		return
	}

	if !isYAMLFile(filename) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "only yaml files are allowed"})
		return
	}

	var req struct {
		NewFilename string `json:"new_filename" binding:"required"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if !isYAMLFile(req.NewFilename) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "only yaml files are allowed"})
		return
	}

	oldPath := filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName, filename)
	newPath := filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName, req.NewFilename)

	if !isPathSafe(oldPath, filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName)) ||
		!isPathSafe(newPath, filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid filename"})
		return
	}

	if _, err := os.Stat(oldPath); os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{"error": "source file does not exist"})
		return
	}

	if _, err := os.Stat(newPath); err == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "destination file already exists"})
		return
	}

	err := os.Rename(oldPath, newPath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	if dirName == "configs" && oldPath == h.appConfig.Mihomo.ConfigPath {
		h.appConfig.Mihomo.ConfigPath = newPath
		if err := h.appConfig.Save(h.configPath); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "file renamed but failed to update app config: " + err.Error()})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{"message": "File renamed successfully"})
}

// DownloadFile godoc
// @Summary Download a file
// @Description Download a specific file
// @Tags Mihomo files
// @Produce octet-stream
// @Param dir path string true "Directory name (configs, proxy_providers, rule_providers)"
// @Param filename path string true "Filename of the file"
// @Success 200 {file} binary "File content"
// @Failure 400 {object} map[string]string "Error message"
// @Failure 500 {object} map[string]string "Error message"
// @Router /mihomo/{dir}/{filename}/download [get]
func (h *MihomoFilesHandler) DownloadFile(c *gin.Context) {
	dirName := c.Param("dir")
	filename := c.Param("filename")

	if !h.validateDir(dirName) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid directory"})
		return
	}

	if !isSupportedReadFile(filename) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "only yaml and md files are allowed"})
		return
	}

	filePath := filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName, filename)

	if !isPathSafe(filePath, filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid filename"})
		return
	}

	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{"error": "file does not exist"})
		return
	}

	c.Header("Content-Description", "File Transfer")
	c.Header("Content-Disposition", "attachment; filename="+filename)
	c.Header("Content-Type", "application/octet-stream")
	c.Header("Content-Transfer-Encoding", "binary")
	c.Header("Cache-Control", "no-cache")

	c.File(filePath)
}

// UploadFile godoc
// @Summary Upload a file
// @Description Upload a new file
// @Tags Mihomo files
// @Accept multipart/form-data
// @Produce json
// @Param dir path string true "Directory name (configs, proxy_providers, rule_providers)"
// @Param file formData file true "File to upload"
// @Success 200 {object} map[string]string "Success message"
// @Failure 400 {object} map[string]string "Error message"
// @Failure 500 {object} map[string]string "Error message"
// @Router /mihomo/{dir}/upload [post]
func (h *MihomoFilesHandler) UploadFile(c *gin.Context) {
	dirName := c.Param("dir")

	if !h.validateDir(dirName) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid directory"})
		return
	}

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "no file uploaded: " + err.Error()})
		return
	}
	defer file.Close()

	filename := header.Filename
	if !isYAMLFile(filename) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "only yaml files are allowed"})
		return
	}

	filePath := filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName, filename)

	if !isPathSafe(filePath, filepath.Join(h.appConfig.Mihomo.WorkingDir, dirName)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid filename"})
		return
	}

	if _, err := os.Stat(filePath); err == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "file already exists"})
		return
	}

	dst, err := os.OpenFile(filePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create file: " + err.Error()})
		return
	}
	defer dst.Close()

	written, err := io.Copy(dst, io.LimitReader(file, (10<<20)+1))
	if err != nil || written > 10<<20 {
		_ = dst.Close()
		_ = os.Remove(filePath)
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "uploaded file exceeds 10 MiB limit"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "File uploaded successfully", "filename": filename})
}

// GetActiveConfigPath godoc
// @Summary Get active config path
// @Description Get the currently active mihomo configuration file path
// @Tags Mihomo files
// @Produce json
// @Success 200 {object} map[string]interface{} "Active config path"
// @Failure 500 {object} map[string]interface{} "Error message"
// @Router /mihomo/active-config [get]
func (h *MihomoFilesHandler) GetActiveConfigPath(c *gin.Context) {
	relativePath := filepath.Base(h.appConfig.Mihomo.ConfigPath)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"active_config": relativePath,
		},
	})
}

// SetActiveConfigPath godoc
// @Summary Set active config path
// @Description Set the active mihomo configuration file path
// @Tags Mihomo files
// @Accept json
// @Produce json
// @Param request body map[string]string true "Filename to set as active"
// @Success 200 {object} map[string]interface{} "Success message"
// @Failure 400 {object} map[string]interface{} "Error message"
// @Failure 404 {object} map[string]interface{} "File not found"
// @Failure 500 {object} map[string]interface{} "Error message"
// @Router /mihomo/active-config [put]
func (h *MihomoFilesHandler) SetActiveConfigPath(c *gin.Context) {
	var req struct {
		Filename string `json:"filename" binding:"required"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if !isYAMLFile(req.Filename) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "only yaml files are allowed"})
		return
	}

	newPath := filepath.Join(h.appConfig.Mihomo.WorkingDir, "configs", req.Filename)

	if !isPathSafe(newPath, filepath.Join(h.appConfig.Mihomo.WorkingDir, "configs")) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid filename"})
		return
	}

	if _, err := os.Stat(newPath); os.IsNotExist(err) {
		c.JSON(http.StatusNotFound, gin.H{"error": "file does not exist"})
		return
	}

	h.appConfig.Mihomo.ConfigPath = newPath
	if err := h.appConfig.Save(h.configPath); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update app config: " + err.Error()})
		return
	}

	if h.appConfig.Mihomo.AutoRestart && h.mihomoService.GetStatus() == "running" {
		if err := h.mihomoService.Restart(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "config updated but failed to restart mihomo: " + err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "Active config updated and mihomo restarted successfully"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Active config updated successfully"})
}

// AutoFixConfig godoc
// @Summary Auto fix Mihomo config content
// @Description Check and auto-fix missing required keys (external-controller, secret, mode) and normalize YAML
// @Tags Mihomo files
// @Accept json
// @Produce json
// @Param request body map[string]string true "Config content to fix"
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]string "Error message"
// @Router /mihomo/configs/autofix [post]
func (h *MihomoFilesHandler) AutoFixConfig(c *gin.Context) {
	var req struct {
		Content string `json:"content" binding:"required"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var root yaml.Node
	if err := yaml.Unmarshal([]byte(req.Content), &root); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid YAML content: " + err.Error()})
		return
	}

	var mappingNode *yaml.Node
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		if root.Content[0].Kind == yaml.MappingNode {
			mappingNode = root.Content[0]
		}
	} else if root.Kind == yaml.MappingNode {
		mappingNode = &root
	}

	if mappingNode == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "YAML root is not a mapping/object"})
		return
	}

	existingKeys := make(map[string]bool)
	for i := 0; i < len(mappingNode.Content); i += 2 {
		existingKeys[mappingNode.Content[i].Value] = true
	}

	var appliedFixes []string

	if !existingKeys["external-controller"] {
		mappingNode.Content = append(mappingNode.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: "external-controller"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: "127.0.0.1:9090"},
		)
		appliedFixes = append(appliedFixes, "Added missing external-controller")
	}

	if !existingKeys["secret"] {
		mappingNode.Content = append(mappingNode.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: "secret"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: ""},
		)
		appliedFixes = append(appliedFixes, "Added missing secret")
	}

	if !existingKeys["mode"] {
		mappingNode.Content = append(mappingNode.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: "mode"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: "rule"},
		)
		appliedFixes = append(appliedFixes, "Added missing mode")
	}

	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	if err := encoder.Encode(&root); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to encode fixed YAML: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"content":       buf.String(),
			"applied_fixes": appliedFixes,
		},
	})
}

// isPathSafe resolves symlinks in the existing prefix, so a symlinked
// file or directory component cannot escape basePath.
func isPathSafe(path string, basePath string) bool {
	return safepath.IsWithin(basePath, path)
}

type SyncProviderRequest struct {
	Dir      string `json:"dir" binding:"required"`
	Filename string `json:"filename" binding:"required"`
}

// SyncProvider godoc
// @Summary Sync a proxy or rule provider from remote URL
// @Description Validate and pull updates for a specific provider
// @Tags Mihomo files
// @Accept json
// @Produce json
// @Param request body SyncProviderRequest true "Sync Request"
// @Success 200 {object} map[string]interface{}
// @Router /mihomo/providers/sync [post]
func (h *MihomoFilesHandler) SyncProvider(c *gin.Context) {
	var req SyncProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}

	if req.Dir != "proxy_providers" && req.Dir != "rule_providers" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "invalid provider directory"})
		return
	}

	providerDir := filepath.Join(h.appConfig.Mihomo.WorkingDir, req.Dir)
	filePath, err := safepath.SafeJoin(providerDir, req.Filename)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "invalid provider filename"})
		return
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "provider file not found: " + err.Error()})
		return
	}

	var parsed map[string]any
	if err := yaml.Unmarshal(data, &parsed); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "failed to parse provider YAML: " + err.Error()})
		return
	}

	subURLVal, ok := parsed["url"]
	if !ok || subURLVal == nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "provider does not contain 'url' key for sync"})
		return
	}

	subURL := fmt.Sprintf("%v", subURLVal)
	opts := ssrfguard.Options{AllowPrivate: h.appConfig.API.AllowPrivateFetch, Timeout: 15 * time.Second}
	if _, err := opts.ValidateURL(subURL); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "invalid provider url: " + err.Error()})
		return
	}

	logger.Infof("Syncing provider %s from URL: %s", req.Filename, ssrfguard.RedactURL(subURL))

	client := ssrfguard.NewClient(opts)
	resp, err := client.Get(subURL)
	if err != nil {
		errStr := "download failed: " + err.Error()
		providerErrorsMu.Lock()
		providerErrors[req.Filename] = errStr
		providerErrorsMu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": errStr})
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errStr := fmt.Sprintf("download failed: HTTP status %d", resp.StatusCode)
		providerErrorsMu.Lock()
		providerErrors[req.Filename] = errStr
		providerErrorsMu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": errStr})
		return
	}

	bodyData, err := ssrfguard.ReadAllLimited(resp.Body, ssrfguard.MaxFetchBytes)
	if err != nil {
		errStr := "failed to read download response: " + err.Error()
		providerErrorsMu.Lock()
		providerErrors[req.Filename] = errStr
		providerErrorsMu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": errStr})
		return
	}

	var temp interface{}
	if err := yaml.Unmarshal(bodyData, &temp); err != nil {
		errStr := "validation failed: downloaded content is not valid YAML: " + err.Error()
		providerErrorsMu.Lock()
		providerErrors[req.Filename] = errStr
		providerErrorsMu.Unlock()
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": errStr})
		return
	}

	// The provider YAML 'path:' is attacker-influencable input: the
	// payload must land inside the working directory, absolute or not.
	var targetPath string
	if payloadPathVal, ok := parsed["path"]; ok && payloadPathVal != nil {
		rawPath := fmt.Sprintf("%v", payloadPathVal)
		resolved, err := safepath.ResolveWithin(h.appConfig.Mihomo.WorkingDir, rawPath)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "provider path escapes working directory"})
			return
		}
		targetPath = resolved
	} else {
		resolved, err := safepath.SafeJoin(h.appConfig.Mihomo.WorkingDir, "providers", filepath.Base(req.Filename))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "invalid provider filename"})
			return
		}
		targetPath = resolved
	}

	if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
		errStr := "failed to create payload directory: " + err.Error()
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": errStr})
		return
	}
	// Re-resolve after MkdirAll in case a component was a symlink.
	if resolved, err := safepath.ResolveWithin(h.appConfig.Mihomo.WorkingDir, targetPath); err == nil {
		targetPath = resolved
	} else {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "provider path escapes working directory"})
		return
	}
	// Payload may only land in a provider directory, never over the
	// active config or app config inside the working directory.
	inProviderDir := false
	for _, dir := range []string{"providers", "proxy_providers", "rule_providers"} {
		if safepath.IsWithin(filepath.Join(h.appConfig.Mihomo.WorkingDir, dir), targetPath) {
			inProviderDir = true
			break
		}
	}
	if !inProviderDir {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "provider path must be inside a provider directory"})
		return
	}
	if info, err := os.Lstat(targetPath); err == nil && info.Mode()&os.ModeSymlink != 0 {
		_ = os.Remove(targetPath)
	}

	if err := os.WriteFile(targetPath, bodyData, 0600); err != nil {
		errStr := "failed to save payload: " + err.Error()
		providerErrorsMu.Lock()
		providerErrors[req.Filename] = errStr
		providerErrorsMu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": errStr})
		return
	}
	_ = os.Chmod(targetPath, 0600)

	providerErrorsMu.Lock()
	delete(providerErrors, req.Filename)
	providerErrorsMu.Unlock()

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Provider synced and validated successfully"})
}
