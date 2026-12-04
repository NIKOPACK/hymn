package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

var validBugBallSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

type jsSDKResponse struct {
	body string
}

func (r jsSDKResponse) VisitGetBugBallSDKResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, err := w.Write([]byte(r.body))
	return err
}

// GetBugBallSDK serves the opt-in Bug Floating Ball widget script when bug_floating_ball is enabled on the team.
func (s *Server) GetBugBallSDK(ctx context.Context, request GetBugBallSDKRequestObject) (GetBugBallSDKResponseObject, error) {
	const disabledScript = "/* hymn bug_floating_ball disabled */\n"

	if s.repo == nil || request.Params.TeamId == nil {
		return jsSDKResponse{body: disabledScript}, nil
	}
	parsedTeamID, err := uuid.Parse(strings.TrimSpace(*request.Params.TeamId))
	if err != nil {
		return jsSDKResponse{body: disabledScript}, nil
	}

	enabled, err := s.repo.IsCapabilityEnabled(ctx, parsedTeamID.String(), "bug_floating_ball")
	if err != nil || !enabled {
		return jsSDKResponse{body: disabledScript}, nil
	}

	slug := ""
	if request.Params.Slug != nil {
		candidateSlug := strings.TrimSpace(*request.Params.Slug)
		if validBugBallSlugPattern.MatchString(candidateSlug) {
			slug = candidateSlug
		}
	}

	teamJSON, _ := json.Marshal(parsedTeamID.String())
	slugJSON, _ := json.Marshal(slug)
	script := fmt.Sprintf(bugBallWidgetTemplate, string(teamJSON), string(slugJSON))
	return jsSDKResponse{body: script}, nil
}

const bugBallWidgetTemplate = `(function(){
  if (typeof window === "undefined" || typeof document === "undefined") return;
  if (window.__HYMN_BUG_BALL_LOADED__) return;
  window.__HYMN_BUG_BALL_LOADED__ = true;

  var TEAM_ID = %s;
  var PREVIEW_SLUG = %s;
  var scriptEl = document.currentScript;
  var BASE_ORIGIN = window.location.origin;
  try {
    if (scriptEl && scriptEl.src) {
      BASE_ORIGIN = new URL(scriptEl.src, window.location.href).origin;
    }
  } catch (e) {}

  var consoleErrors = [];
  var networkErrors = [];
  var MAX_LOGS = 20;

  function pushLog(arr, entry) {
    arr.push(entry);
    if (arr.length > MAX_LOGS) arr.shift();
  }

  var origConsoleError = console.error;
  console.error = function() {
    try {
      var parts = [];
      for (var i = 0; i < arguments.length; i++) {
        parts.push(String(arguments[i]));
      }
      pushLog(consoleErrors, { message: parts.join(" "), ts: new Date().toISOString() });
    } catch (e) {}
    if (origConsoleError) return origConsoleError.apply(console, arguments);
  };

  window.addEventListener("error", function(ev) {
    pushLog(consoleErrors, { message: String(ev.message || "Script error"), ts: new Date().toISOString() });
  });

  window.addEventListener("unhandledrejection", function(ev) {
    pushLog(consoleErrors, { message: "Unhandled rejection: " + String(ev.reason || ""), ts: new Date().toISOString() });
  });

  if (typeof window.fetch === "function") {
    var origFetch = window.fetch;
    window.fetch = function() {
      var target = String((arguments[0] && arguments[0].url) ? arguments[0].url : arguments[0] || "");
      return origFetch.apply(window, arguments).then(function(resp) {
        if (resp && resp.status >= 400) {
          pushLog(networkErrors, { url: target, status: resp.status, ts: new Date().toISOString() });
        }
        return resp;
      }, function(err) {
        pushLog(networkErrors, { url: target, status: 0, error: String(err), ts: new Date().toISOString() });
        throw err;
      });
    };
  }

  function makeEl(tag, text) {
    var el = document.createElement(tag);
    if (text !== undefined) el.textContent = text;
    return el;
  }

  var pill = makeEl("button", "Report Bug");
  pill.type = "button";
  pill.setAttribute("aria-label", "Report Bug");
  pill.style.position = "fixed";
  pill.style.right = "16px";
  pill.style.bottom = "16px";
  pill.style.zIndex = "2147483647";
  pill.style.background = "#18181b";
  pill.style.color = "#f4f4f5";
  pill.style.border = "1px solid #3f3f46";
  pill.style.padding = "6px 12px";
  pill.style.fontFamily = "ui-monospace, monospace";
  pill.style.fontSize = "12px";
  pill.style.cursor = "pointer";

  var modal = null;

  function openModal() {
    if (modal) return;
    var annotations = [];
    var tool = "rect";
    var drawing = false;
    var startX = 0;
    var startY = 0;

    modal = makeEl("div");
    modal.setAttribute("role", "dialog");
    modal.setAttribute("aria-modal", "true");
    modal.style.position = "fixed";
    modal.style.inset = "0";
    modal.style.zIndex = "2147483647";
    modal.style.background = "rgba(0,0,0,0.65)";
    modal.style.display = "flex";
    modal.style.alignItems = "center";
    modal.style.justifyContent = "center";
    modal.style.padding = "16px";

    var panel = makeEl("div");
    panel.style.width = "460px";
    panel.style.maxWidth = "100%%";
    panel.style.background = "#09090b";
    panel.style.color = "#f4f4f5";
    panel.style.border = "1px solid #27272a";
    panel.style.padding = "16px";
    panel.style.fontFamily = "system-ui, sans-serif";
    panel.style.fontSize = "12px";

    var header = makeEl("div");
    header.style.display = "flex";
    header.style.justifyContent = "space-between";
    header.style.marginBottom = "10px";
    var heading = makeEl("strong", "Hymn Bug Ball");
    var closeBtn = makeEl("button", "Close");
    closeBtn.type = "button";
    closeBtn.style.background = "transparent";
    closeBtn.style.color = "#a1a1aa";
    closeBtn.style.border = "1px solid #27272a";
    closeBtn.style.padding = "2px 8px";
    closeBtn.style.cursor = "pointer";
    closeBtn.addEventListener("click", function() {
      if (modal && modal.parentNode) modal.parentNode.removeChild(modal);
      modal = null;
    });
    header.appendChild(heading);
    header.appendChild(closeBtn);
    panel.appendChild(header);

    var toolbar = makeEl("div");
    toolbar.style.display = "flex";
    toolbar.style.gap = "6px";
    toolbar.style.marginBottom = "8px";
    ["rect", "pen", "text"].forEach(function(mode) {
      var btn = makeEl("button", mode);
      btn.type = "button";
      btn.style.border = "1px solid #3f3f46";
      btn.style.background = mode === tool ? "#27272a" : "#09090b";
      btn.style.color = "#e4e4e7";
      btn.style.padding = "2px 8px";
      btn.style.cursor = "pointer";
      btn.addEventListener("click", function() { tool = mode; });
      toolbar.appendChild(btn);
    });
    panel.appendChild(toolbar);

    var canvas = makeEl("canvas");
    canvas.width = 420;
    canvas.height = 180;
    canvas.style.width = "100%%";
    canvas.style.height = "180px";
    canvas.style.border = "1px solid #27272a";
    canvas.style.background = "#18181b";
    canvas.style.marginBottom = "10px";
    var ctx = canvas.getContext("2d");
    if (ctx) {
      ctx.fillStyle = "#18181b";
      ctx.fillRect(0, 0, canvas.width, canvas.height);
      ctx.fillStyle = "#a1a1aa";
      ctx.font = "11px monospace";
      ctx.fillText(window.location.href.slice(0, 56), 8, 18);
      if (PREVIEW_SLUG) ctx.fillText("slug: " + PREVIEW_SLUG, 8, 34);
    }

    canvas.addEventListener("mousedown", function(e) {
      var rect = canvas.getBoundingClientRect();
      startX = (e.clientX - rect.left) * (canvas.width / rect.width);
      startY = (e.clientY - rect.top) * (canvas.height / rect.height);
      if (tool === "text") {
        var note = window.prompt("Annotation text:");
        if (note && ctx) {
          ctx.fillStyle = "#f43f5e";
          ctx.font = "12px sans-serif";
          ctx.fillText(note, startX, startY);
          annotations.push({ type: "text", x: Math.round(startX), y: Math.round(startY), text: note });
        }
        return;
      }
      drawing = true;
      if (tool === "pen" && ctx) {
        ctx.strokeStyle = "#f43f5e";
        ctx.lineWidth = 2;
        ctx.beginPath();
        ctx.moveTo(startX, startY);
        annotations.push({ type: "pen", x: Math.round(startX), y: Math.round(startY) });
      }
    });

    canvas.addEventListener("mousemove", function(e) {
      if (!drawing || tool !== "pen" || !ctx) return;
      var rect = canvas.getBoundingClientRect();
      var x = (e.clientX - rect.left) * (canvas.width / rect.width);
      var y = (e.clientY - rect.top) * (canvas.height / rect.height);
      ctx.lineTo(x, y);
      ctx.stroke();
    });

    canvas.addEventListener("mouseup", function(e) {
      if (!drawing) return;
      drawing = false;
      var rect = canvas.getBoundingClientRect();
      var endX = (e.clientX - rect.left) * (canvas.width / rect.width);
      var endY = (e.clientY - rect.top) * (canvas.height / rect.height);
      if (tool === "rect" && ctx) {
        ctx.strokeStyle = "#f43f5e";
        ctx.lineWidth = 2;
        ctx.strokeRect(startX, startY, endX - startX, endY - startY);
        annotations.push({ type: "rect", x: Math.round(startX), y: Math.round(startY), w: Math.round(endX - startX), h: Math.round(endY - startY) });
      }
    });
    panel.appendChild(canvas);

    var titleInput = makeEl("input");
    titleInput.placeholder = "One-sentence bug summary";
    titleInput.style.width = "100%%";
    titleInput.style.boxSizing = "border-box";
    titleInput.style.background = "#18181b";
    titleInput.style.color = "#f4f4f5";
    titleInput.style.border = "1px solid #27272a";
    titleInput.style.padding = "6px 8px";
    titleInput.style.marginBottom = "8px";
    panel.appendChild(titleInput);

    var reproInput = makeEl("textarea");
    reproInput.rows = 2;
    reproInput.placeholder = "Repro steps (optional)";
    reproInput.style.width = "100%%";
    reproInput.style.boxSizing = "border-box";
    reproInput.style.background = "#18181b";
    reproInput.style.color = "#f4f4f5";
    reproInput.style.border = "1px solid #27272a";
    reproInput.style.padding = "6px 8px";
    reproInput.style.marginBottom = "8px";
    panel.appendChild(reproInput);

    var statusMsg = makeEl("div", "");
    statusMsg.style.marginBottom = "8px";
    statusMsg.style.color = "#a1a1aa";
    panel.appendChild(statusMsg);

    var submitBtn = makeEl("button", "Submit Bug");
    submitBtn.type = "button";
    submitBtn.style.background = "#f4f4f5";
    submitBtn.style.color = "#09090b";
    submitBtn.style.border = "1px solid #d4d4d8";
    submitBtn.style.padding = "6px 12px";
    submitBtn.style.fontWeight = "600";
    submitBtn.style.cursor = "pointer";
    submitBtn.addEventListener("click", function() {
      var title = titleInput.value.trim();
      if (!title) {
        statusMsg.textContent = "Summary is required";
        return;
      }
      var shot = "";
      try { shot = canvas.toDataURL("image/png"); } catch (e) {}
      statusMsg.textContent = "Submitting...";
      fetch(BASE_ORIGIN + "/api/v1/teams/" + TEAM_ID + "/bugs", {
        method: "POST",
        credentials: "include",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          title: title,
          reproSteps: reproInput.value.trim(),
          previewUrl: window.location.href,
          viewport: String(window.innerWidth) + "x" + String(window.innerHeight),
          userAgent: navigator.userAgent,
          screenshotDataUrl: shot,
          annotationsJson: JSON.stringify(annotations),
          consoleErrorsJson: JSON.stringify(consoleErrors),
          networkErrorsJson: JSON.stringify(networkErrors)
        })
      }).then(function(res) {
        if (!res.ok) {
          statusMsg.textContent = "Submit failed (" + String(res.status) + ")";
          return;
        }
        statusMsg.textContent = "Bug recorded.";
        setTimeout(function() {
          if (modal && modal.parentNode) modal.parentNode.removeChild(modal);
          modal = null;
        }, 700);
      }).catch(function() {
        statusMsg.textContent = "Network error submitting bug";
      });
    });
    panel.appendChild(submitBtn);

    modal.appendChild(panel);
    document.body.appendChild(modal);
  }

  pill.addEventListener("click", openModal);
  if (document.body) {
    document.body.appendChild(pill);
  } else {
    window.addEventListener("DOMContentLoaded", function() {
      if (document.body) document.body.appendChild(pill);
    });
  }
})();
`
