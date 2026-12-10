package api

import (
	"context"
	"encoding/json"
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
// When rrweb_replay is disabled, zero replay recorder listeners or buffers are emitted.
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

	rrwebEnabled, rrwebErr := s.repo.IsCapabilityEnabled(ctx, parsedTeamID.String(), "rrweb_replay")
	if rrwebErr != nil {
		rrwebEnabled = false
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

	replaySnippet := ""
	pillLabel := "Report Bug"
	attachReplayField := ""
	if rrwebEnabled {
		replaySnippet = bugBallReplayRecorderSnippet
		pillLabel = "Report Bug · 60s"
		attachReplayField = "          replayEventsJson: serializeReplayEvents(),\n"
	}

	replacer := strings.NewReplacer(
		"__HYMN_TEAM_ID__", string(teamJSON),
		"__HYMN_PREVIEW_SLUG__", string(slugJSON),
		"__HYMN_PILL_LABEL__", pillLabel,
		"__HYMN_REPLAY_RECORDER__", replaySnippet,
		"__HYMN_ATTACH_REPLAY_FIELD__", attachReplayField,
	)
	return jsSDKResponse{body: replacer.Replace(bugBallWidgetTemplate)}, nil
}

const bugBallReplayRecorderSnippet = `
  var REPLAY_WINDOW_MS = 60000;
  var REPLAY_MAX_EVENTS = 500;
  var REPLAY_MAX_BYTES = 409600;
  var replayEvents = [];
  var replayTextEncoder = typeof TextEncoder === "function" ? new TextEncoder() : null;

  function utf8ByteLength(str) {
    if (replayTextEncoder) {
      return replayTextEncoder.encode(str).length;
    }
    var bytes = 0;
    for (var i = 0; i < str.length; i++) {
      var code = str.charCodeAt(i);
      if (code < 0x80) {
        bytes += 1;
      } else if (code < 0x800) {
        bytes += 2;
      } else if (code >= 0xd800 && code <= 0xdbff && i + 1 < str.length) {
        var next = str.charCodeAt(i + 1);
        if (next >= 0xdc00 && next <= 0xdfff) {
          bytes += 4;
          i++;
        } else {
          bytes += 3;
        }
      } else {
        bytes += 3;
      }
    }
    return bytes;
  }

  function pruneReplay(now) {
    while (replayEvents.length > 0 && (now - replayEvents[0].timestamp) > REPLAY_WINDOW_MS) {
      replayEvents.shift();
    }
    if (replayEvents.length > REPLAY_MAX_EVENTS) {
      replayEvents.splice(0, replayEvents.length - REPLAY_MAX_EVENTS);
    }
  }

  function pushReplayEvent(ev) {
    if (!ev || typeof ev !== "object") return;
    var now = typeof ev.timestamp === "number" ? ev.timestamp : Date.now();
    ev.timestamp = now;
    replayEvents.push(ev);
    pruneReplay(now);
  }

  function serializeReplayEvents() {
    var now = Date.now();
    pruneReplay(now);
    var copy = replayEvents.slice();
    var jsonStr = JSON.stringify(copy);
    while (utf8ByteLength(jsonStr) > REPLAY_MAX_BYTES && copy.length > 1) {
      copy.shift();
      jsonStr = JSON.stringify(copy);
    }
    if (utf8ByteLength(jsonStr) > REPLAY_MAX_BYTES) {
      return "[]";
    }
    return jsonStr;
  }

  function safeSelector(el) {
    if (!el || !el.tagName) return "unknown";
    var tag = String(el.tagName).toLowerCase();
    if (el.id) return tag + "#" + String(el.id).slice(0, 48);
    var role = el.getAttribute ? el.getAttribute("role") : "";
    if (role) return tag + "[role=" + String(role).slice(0, 24) + "]";
    return tag;
  }

  function isSensitiveInput(el) {
    if (!el) return true;
    var t = String(el.type || "").toLowerCase();
    if (t === "password" || t === "hidden") return true;
    if (el.hasAttribute && el.hasAttribute("data-hymn-private")) return true;
    if (el.closest && el.closest("[data-hymn-private]")) return true;
    var ac = String(el.getAttribute ? (el.getAttribute("autocomplete") || "") : "").toLowerCase();
    if (ac.indexOf("cc-") !== -1 || ac.indexOf("password") !== -1 || ac.indexOf("one-time-code") !== -1) return true;
    var labelHints = [
      el.name || "",
      el.id || "",
      el.getAttribute ? (el.getAttribute("aria-label") || "") : ""
    ].join(" ").toLowerCase();
    return /(pass|secret|token|key|auth|card|cvv|ssn|credit|otp|totp|2fa|verification[_-]?code)/.test(labelHints);
  }

  function recordSnapshot() {
    var totalNodes = 0;
    try { totalNodes = document.querySelectorAll("*").length; } catch (e) {}
    pushReplayEvent({
      type: "snapshot",
      timestamp: Date.now(),
      url: scrubUrl(window.location.href),
      viewport: String(window.innerWidth || 0) + "x" + String(window.innerHeight || 0),
      title: String(document.title || "").slice(0, 120),
      nodeCount: totalNodes
    });
  }

  recordSnapshot();

  document.addEventListener("click", function(ev) {
    var target = ev.target;
    if (target && target.closest && target.closest("[data-hymn-bug-ball]")) return;
    pushReplayEvent({
      type: "click",
      timestamp: Date.now(),
      target: safeSelector(target),
      x: Math.round(ev.clientX || 0),
      y: Math.round(ev.clientY || 0)
    });
  }, true);

  function recordInputOrChange(ev) {
    var target = ev.target;
    if (!target || (target.closest && target.closest("[data-hymn-bug-ball]"))) return;
    var masked = isSensitiveInput(target);
    var val = masked ? "[REDACTED]" : String(target.value || "").slice(0, 120);
    pushReplayEvent({
      type: "input",
      timestamp: Date.now(),
      target: safeSelector(target),
      inputType: String(target.type || "text").toLowerCase(),
      isPrivate: masked,
      value: val
    });
  }

  document.addEventListener("input", recordInputOrChange, true);
  document.addEventListener("change", recordInputOrChange, true);

  var lastScrollTs = 0;
  window.addEventListener("scroll", function() {
    var now = Date.now();
    if (now - lastScrollTs < 250) return;
    lastScrollTs = now;
    pushReplayEvent({
      type: "scroll",
      timestamp: now,
      x: Math.round(window.scrollX || 0),
      y: Math.round(window.scrollY || 0)
    });
  }, { passive: true });

  window.addEventListener("popstate", function() {
    pushReplayEvent({ type: "navigation", timestamp: Date.now(), url: scrubUrl(window.location.href) });
  });
  window.addEventListener("hashchange", function() {
    pushReplayEvent({ type: "navigation", timestamp: Date.now(), url: scrubUrl(window.location.href) });
  });

  if (typeof MutationObserver === "function" && document.documentElement) {
    var pendingMutations = 0;
    var mutationTimer = null;
    var observer = new MutationObserver(function(mutations) {
      for (var i = 0; i < mutations.length; i++) {
        var m = mutations[i];
        if (m.target && m.target.closest && m.target.closest("[data-hymn-bug-ball]")) continue;
        pendingMutations++;
      }
      if (pendingMutations > 0 && !mutationTimer) {
        mutationTimer = setTimeout(function() {
          var count = pendingMutations;
          pendingMutations = 0;
          mutationTimer = null;
          pushReplayEvent({
            type: "mutation",
            timestamp: Date.now(),
            addedOrChanged: count,
            url: scrubUrl(window.location.href)
          });
        }, 250);
      }
    });
    observer.observe(document.documentElement, { childList: true, subtree: true, attributes: true });
  }
`

const bugBallWidgetTemplate = `(function(){
  if (typeof window === "undefined" || typeof document === "undefined") return;
  if (window.__HYMN_BUG_BALL_LOADED__) return;
  window.__HYMN_BUG_BALL_LOADED__ = true;

  var TEAM_ID = __HYMN_TEAM_ID__;
  var PREVIEW_SLUG = __HYMN_PREVIEW_SLUG__;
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

  var SENSITIVE_QUERY_PARAM = /^(token|secret|password|passwd|api_key|apikey|key|auth|access_token|refresh_token|id_token|auth_token|client_secret|csrf_token|code|session|session_id)$/i;

  function scrubUrlWithOrigin(raw, includeOrigin) {
    try {
      var u = new URL(String(raw || ""), window.location.href);
      u.username = "";
      u.password = "";
      u.hash = "";
      u.searchParams.forEach(function(_, k) {
        if (SENSITIVE_QUERY_PARAM.test(k)) u.searchParams.set(k, "[REDACTED]");
      });
      if (includeOrigin && u.origin && u.origin !== "null") {
        return u.origin + u.pathname + u.search;
      }
      return u.pathname + u.search;
    } catch (e) {
      return String(raw || "").split("#")[0].split("?")[0];
    }
  }

  function scrubUrl(raw) {
    return scrubUrlWithOrigin(raw, false);
  }

  function scrubFullUrl(raw) {
    return scrubUrlWithOrigin(raw, true);
  }

  function pushLog(arr, entry) {
    arr.push(entry);
    if (arr.length > MAX_LOGS) arr.shift();
  }
__HYMN_REPLAY_RECORDER__
  var origConsoleError = console.error;
  console.error = function() {
    try {
      var parts = [];
      for (var i = 0; i < arguments.length; i++) {
        parts.push(String(arguments[i]));
      }
      var msg = parts.join(" ").slice(0, 1024);
      pushLog(consoleErrors, { message: msg, ts: new Date().toISOString() });
      if (typeof pushReplayEvent === "function") {
        pushReplayEvent({ type: "console", timestamp: Date.now(), level: "error", message: msg.slice(0, 240) });
      }
    } catch (e) {}
    if (origConsoleError) return origConsoleError.apply(console, arguments);
  };

  window.addEventListener("error", function(ev) {
    var msg = String(ev.message || "Script error");
    pushLog(consoleErrors, { message: msg, ts: new Date().toISOString() });
    if (typeof pushReplayEvent === "function") {
      pushReplayEvent({ type: "console", timestamp: Date.now(), level: "error", message: msg.slice(0, 240) });
    }
  });

  window.addEventListener("unhandledrejection", function(ev) {
    var msg = "Unhandled rejection: " + String(ev.reason || "");
    pushLog(consoleErrors, { message: msg, ts: new Date().toISOString() });
    if (typeof pushReplayEvent === "function") {
      pushReplayEvent({ type: "console", timestamp: Date.now(), level: "error", message: msg.slice(0, 240) });
    }
  });

  if (typeof window.fetch === "function") {
    var origFetch = window.fetch;
    window.fetch = function() {
      var rawTarget = String((arguments[0] && arguments[0].url) ? arguments[0].url : arguments[0] || "");
      var safeTarget = scrubUrl(rawTarget);
      var rawMethod = (arguments[1] && arguments[1].method) || (arguments[0] && arguments[0].method) || "GET";
      var method = String(rawMethod).toUpperCase();
      return origFetch.apply(window, arguments).then(function(resp) {
        if (resp && resp.status >= 400) {
          pushLog(networkErrors, { url: safeTarget, status: resp.status, ts: new Date().toISOString() });
        }
        if (typeof pushReplayEvent === "function") {
          pushReplayEvent({ type: "network", timestamp: Date.now(), method: method, url: safeTarget, status: resp ? resp.status : 0 });
        }
        return resp;
      }, function(err) {
        pushLog(networkErrors, { url: safeTarget, status: 0, error: String(err), ts: new Date().toISOString() });
        if (typeof pushReplayEvent === "function") {
          pushReplayEvent({ type: "network", timestamp: Date.now(), method: method, url: safeTarget, status: 0 });
        }
        throw err;
      });
    };
  }

  function makeEl(tag, text) {
    var el = document.createElement(tag);
    if (text !== undefined) el.textContent = text;
    return el;
  }

  var pill = makeEl("button", "__HYMN_PILL_LABEL__");
  pill.type = "button";
  pill.setAttribute("aria-label", "__HYMN_PILL_LABEL__");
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
    modal.setAttribute("data-hymn-bug-ball", "1");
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
    panel.style.width = "680px";
    panel.style.maxWidth = "100%";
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

    var bgCanvas = makeEl("canvas");
    bgCanvas.width = 640;
    bgCanvas.height = 360;
    var bgCtx = bgCanvas.getContext("2d");

    var canvas = makeEl("canvas");
    canvas.width = 640;
    canvas.height = 360;
    canvas.style.width = "100%";
    canvas.style.height = "auto";
    canvas.style.aspectRatio = "16 / 9";
    canvas.style.border = "1px solid #27272a";
    canvas.style.background = "#18181b";
    canvas.style.marginBottom = "10px";
    var ctx = canvas.getContext("2d");
    var activePen = null;

    function redrawCanvas() {
      if (!ctx) return;
      ctx.clearRect(0, 0, canvas.width, canvas.height);
      ctx.drawImage(bgCanvas, 0, 0, canvas.width, canvas.height);
      annotations.forEach(function(item) {
        if (item.type === "rect") {
          ctx.strokeStyle = "#f43f5e";
          ctx.lineWidth = 2;
          ctx.strokeRect(item.x, item.y, item.w, item.h);
        } else if (item.type === "text" && item.text) {
          ctx.fillStyle = "#f43f5e";
          ctx.font = "12px sans-serif";
          ctx.fillText(item.text, item.x, item.y);
        } else if (item.type === "pen" && Array.isArray(item.points) && item.points.length > 0) {
          ctx.strokeStyle = "#f43f5e";
          ctx.lineWidth = 2;
          ctx.beginPath();
          ctx.moveTo(item.points[0].x, item.points[0].y);
          for (var i = 1; i < item.points.length; i++) {
            ctx.lineTo(item.points[i].x, item.points[i].y);
          }
          ctx.stroke();
        }
      });
    }

    function drawWireframeViewport() {
      if (!bgCtx) return;
      bgCtx.fillStyle = "#18181b";
      bgCtx.fillRect(0, 0, bgCanvas.width, bgCanvas.height);
      var vw = Math.max(window.innerWidth || 1, 1);
      var vh = Math.max(window.innerHeight || 1, 1);
      var nodes = document.querySelectorAll("header,nav,main,section,article,aside,footer,form,table,h1,h2,h3,button,input,img,a");
      var drawn = 0;
      for (var i = 0; i < nodes.length && drawn < 80; i++) {
        var el = nodes[i];
        if (el.closest && (el.closest("[data-hymn-bug-ball]") || el.closest("[data-hymn-private]"))) continue;
        var r = el.getBoundingClientRect();
        if (!r || r.width < 8 || r.height < 8 || r.bottom < 0 || r.right < 0 || r.top > vh || r.left > vw) continue;
        var sx = Math.max(0, (r.left / vw) * bgCanvas.width);
        var sy = Math.max(0, (r.top / vh) * bgCanvas.height);
        var sw = Math.min(bgCanvas.width - sx, (r.width / vw) * bgCanvas.width);
        var sh = Math.min(bgCanvas.height - sy, (r.height / vh) * bgCanvas.height);
        if (sw < 2 || sh < 2) continue;
        bgCtx.strokeStyle = "#3f3f46";
        bgCtx.lineWidth = 1;
        bgCtx.strokeRect(sx, sy, sw, sh);
        var tag = (el.tagName || "").toLowerCase();
        if (tag === "h1" || tag === "h2" || tag === "h3" || tag === "button") {
          var txt = (el.textContent || "").trim().slice(0, 28);
          if (txt) {
            bgCtx.fillStyle = "#71717a";
            bgCtx.font = "9px monospace";
            bgCtx.fillText(txt, sx + 3, Math.min(sy + 11, bgCanvas.height - 4));
          }
        }
        drawn++;
      }
      bgCtx.fillStyle = "rgba(9,9,11,0.85)";
      bgCtx.fillRect(0, 0, bgCanvas.width, 22);
      bgCtx.fillStyle = "#a1a1aa";
      bgCtx.font = "11px monospace";
      bgCtx.fillText(scrubFullUrl(window.location.href).slice(0, 72) + (PREVIEW_SLUG ? " [" + PREVIEW_SLUG + "]" : ""), 8, 15);
      redrawCanvas();
    }

    function attemptDomForeignObjectCapture() {
      try {
        if (!bgCtx || typeof XMLSerializer === "undefined") return;
        var clone = document.documentElement.cloneNode(true);
        var removeList = clone.querySelectorAll("[data-hymn-bug-ball],script,iframe");
        for (var i = 0; i < removeList.length; i++) {
          if (removeList[i].parentNode) removeList[i].parentNode.removeChild(removeList[i]);
        }
        var privateList = clone.querySelectorAll("[data-hymn-private]");
        for (var j = 0; j < privateList.length; j++) {
          var privEl = privateList[j];
          privEl.textContent = "[REDACTED]";
          if ("value" in privEl) privEl.value = "";
          if (privEl.removeAttribute) privEl.removeAttribute("value");
        }
        var formFields = clone.querySelectorAll('input[type="password"], input[type="hidden"], input, textarea');
        for (var k = 0; k < formFields.length; k++) {
          var field = formFields[k];
          var fType = String(field.getAttribute ? field.getAttribute("type") || "" : "").toLowerCase();
          var fAuto = String(field.getAttribute ? field.getAttribute("autocomplete") || "" : "").toLowerCase();
          var fMeta = (String(field.name || "") + " " + String(field.id || "") + " " + String(field.getAttribute ? field.getAttribute("aria-label") || "" : "")).toLowerCase();
          var sensitive = fType === "password" || fType === "hidden" ||
            fAuto.indexOf("password") !== -1 || fAuto.indexOf("cc-") !== -1 ||
            /(pass|secret|token|key|auth|card|cvv|ssn|credit)/.test(fMeta);
          if (sensitive) {
            if ("value" in field) field.value = "";
            if (field.setAttribute) field.setAttribute("value", "[REDACTED]");
            if (field.tagName && field.tagName.toLowerCase() === "textarea") {
              field.textContent = "[REDACTED]";
            }
          }
        }
        var vw = Math.max(window.innerWidth || 1280, 320);
        var vh = Math.max(window.innerHeight || 720, 240);
        var xhtml = new XMLSerializer().serializeToString(clone);
        var svg = '<svg xmlns="http://www.w3.org/2000/svg" width="' + vw + '" height="' + vh + '"><foreignObject width="' + vw + '" height="' + vh + '">' + xhtml + '</foreignObject></svg>';
        var img = new Image();
        img.onload = function() {
          try {
            var probe = makeEl("canvas");
            probe.width = bgCanvas.width;
            probe.height = bgCanvas.height;
            var pCtx = probe.getContext("2d");
            if (!pCtx) return;
            pCtx.fillStyle = "#09090b";
            pCtx.fillRect(0, 0, probe.width, probe.height);
            pCtx.drawImage(img, 0, 0, probe.width, probe.height);
            probe.toDataURL("image/png");
            bgCtx.clearRect(0, 0, bgCanvas.width, bgCanvas.height);
            bgCtx.drawImage(probe, 0, 0);
            redrawCanvas();
          } catch (e) {}
        };
        img.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg);
      } catch (e) {}
    }

    drawWireframeViewport();
    attemptDomForeignObjectCapture();

    var clearBtn = makeEl("button", "Clear");
    clearBtn.type = "button";
    clearBtn.style.border = "1px solid #3f3f46";
    clearBtn.style.background = "#09090b";
    clearBtn.style.color = "#e4e4e7";
    clearBtn.style.padding = "2px 8px";
    clearBtn.style.cursor = "pointer";
    clearBtn.addEventListener("click", function() {
      annotations = [];
      redrawCanvas();
    });
    toolbar.appendChild(clearBtn);

    if (navigator.mediaDevices && navigator.mediaDevices.getDisplayMedia) {
      var capBtn = makeEl("button", "Capture Screen");
      capBtn.type = "button";
      capBtn.style.border = "1px solid #3f3f46";
      capBtn.style.background = "#09090b";
      capBtn.style.color = "#e4e4e7";
      capBtn.style.padding = "2px 8px";
      capBtn.style.cursor = "pointer";
      capBtn.addEventListener("click", function() {
        navigator.mediaDevices.getDisplayMedia({ video: true }).then(function(stream) {
          var video = makeEl("video");
          video.srcObject = stream;
          video.muted = true;
          video.onloadedmetadata = function() {
            video.play();
            setTimeout(function() {
              if (bgCtx) {
                bgCtx.drawImage(video, 0, 0, bgCanvas.width, bgCanvas.height);
                redrawCanvas();
              }
              stream.getTracks().forEach(function(t) { t.stop(); });
            }, 80);
          };
        }).catch(function() {});
      });
      toolbar.appendChild(capBtn);
    }

    canvas.addEventListener("mousedown", function(e) {
      var rect = canvas.getBoundingClientRect();
      startX = (e.clientX - rect.left) * (canvas.width / rect.width);
      startY = (e.clientY - rect.top) * (canvas.height / rect.height);
      if (tool === "text") {
        var note = window.prompt("Annotation text:");
        if (note && ctx) {
          annotations.push({ type: "text", x: Math.round(startX), y: Math.round(startY), text: note });
          redrawCanvas();
        }
        return;
      }
      drawing = true;
      if (tool === "pen" && ctx) {
        activePen = { type: "pen", points: [{ x: Math.round(startX), y: Math.round(startY) }] };
        annotations.push(activePen);
        redrawCanvas();
      }
    });

    canvas.addEventListener("mousemove", function(e) {
      if (!drawing || tool !== "pen" || !ctx || !activePen) return;
      var rect = canvas.getBoundingClientRect();
      var x = (e.clientX - rect.left) * (canvas.width / rect.width);
      var y = (e.clientY - rect.top) * (canvas.height / rect.height);
      activePen.points.push({ x: Math.round(x), y: Math.round(y) });
      redrawCanvas();
    });

    canvas.addEventListener("mouseup", function(e) {
      if (!drawing) return;
      drawing = false;
      activePen = null;
      var rect = canvas.getBoundingClientRect();
      var endX = (e.clientX - rect.left) * (canvas.width / rect.width);
      var endY = (e.clientY - rect.top) * (canvas.height / rect.height);
      if (tool === "rect" && ctx) {
        annotations.push({ type: "rect", x: Math.round(startX), y: Math.round(startY), w: Math.round(endX - startX), h: Math.round(endY - startY) });
        redrawCanvas();
      }
    });
    panel.appendChild(canvas);

    var titleInput = makeEl("input");
    titleInput.placeholder = "One-sentence bug summary";
    titleInput.style.width = "100%";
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
    reproInput.style.width = "100%";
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
          previewUrl: scrubFullUrl(window.location.href),
          viewport: String(window.innerWidth) + "x" + String(window.innerHeight),
          userAgent: navigator.userAgent,
          screenshotDataUrl: shot,
          annotationsJson: JSON.stringify(annotations),
          consoleErrorsJson: JSON.stringify(consoleErrors),
__HYMN_ATTACH_REPLAY_FIELD__          networkErrorsJson: JSON.stringify(networkErrors)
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

  pill.setAttribute("data-hymn-bug-ball", "1");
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
