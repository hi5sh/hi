// Package hi holds the files the hi binary carries: templates, skills, the
// team pages' scripts, recipes, and bundles. Go embeds files only from a
// package's own folder and below, so they are embedded here, at the root,
// and internal/cli uses them.
package hi

import "embed"

// BuiltinBundleFiles are the bundles hi agent --bundle takes.
//
//go:embed bundles/*.json
var BuiltinBundleFiles embed.FS

// ServeLlamaCppScript builds and starts llama.cpp on a rented machine.
//
//go:embed scripts/compute/serve-llama-cpp.sh
var ServeLlamaCppScript []byte

// SetupScript is the workstation installer behind hi install.
//
//go:embed scripts/install.sh
var SetupScript []byte

// BuiltinRecipeFiles are hi serve's tested recipes.
//
//go:embed recipes
var BuiltinRecipeFiles embed.FS

// HiSkill is the skill that teaches agents to use hi.
//
//go:embed skills/hi/SKILL.md
var HiSkill []byte

// AppDevSkills are the skills a team's dev box gets.
//
//go:embed skills/hi/app
var AppDevSkills embed.FS

// AppDevPageHTML, AppDevPageScript, and AppDevPageStyle are the dev page.
//
//go:embed helper/dev/page.html
var AppDevPageHTML []byte

//go:embed helper/dev/dev.js
var AppDevPageScript []byte

//go:embed helper/dev/dev.css
var AppDevPageStyle []byte

// AppCanvasScript and AppCanvasStyle are the dev page's Canvas mode, which
// the page loads when someone picks it; AppFontHand is its handwriting,
// Architects Daughter (third_party/architects-daughter, OFL).
//
//go:embed helper/dev/canvas.js
var AppCanvasScript []byte

//go:embed helper/dev/canvas.css
var AppCanvasStyle []byte

//go:embed third_party/architects-daughter/architects-daughter.woff2
var AppFontHand []byte

// AppPresenceScript is who's on the page: the admin page's and the dev
// page's top bar.
//
//go:embed helper/dev/presence.js
var AppPresenceScript []byte

// AppThemeScript is the page's theme, Paseo's and its others: the admin
// page's and the dev page's, applied before they draw.
//
//go:embed helper/dev/theme.js
var AppThemeScript []byte

// AppRevealScript is the eye on the fields that hide what's typed: the
// admin page's and the dev page's.
//
//go:embed helper/dev/reveal.js
var AppRevealScript []byte

// AppFontSans and AppFontMono are Geist's variable fonts (third_party/geist,
// OFL): the typeface of the admin page, the dev page, and the helper,
// served beside dev.css and under the helper's /__hi/.
//
//go:embed third_party/geist/Geist-Variable.woff2
var AppFontSans []byte

//go:embed third_party/geist/GeistMono-Variable.woff2
var AppFontMono []byte

// AppIcons are hi5's icons, for a page people install as an app.
//
//go:embed helper/icons/*.png
var AppIcons embed.FS

// AdminPageHTML, AdminPageScripts, and AdminPageStyle are the admin page
// (hi admin), which loads the dev page's stylesheet too.
//
//go:embed helper/admin/page.html
var AdminPageHTML []byte

// AdminPageScripts are the admin page's script, in parts, one per part
// of the page: the page gets them as one script, in the order of their
// names (admin.js).
//
//go:embed helper/admin/js/*.js
var AdminPageScripts embed.FS

//go:embed helper/admin/admin.css
var AdminPageStyle []byte

// AdminWallHTML and AdminWallScript are a wall screen's page: the org's
// Running and Requests, read-only, from a wall link.
//
//go:embed helper/admin/wall.html
var AdminWallHTML []byte

//go:embed helper/admin/wall.js
var AdminWallScript []byte

// AppXtermScript, AppXtermStyle, and AppXtermFit are the dev page's terminal.
//
//go:embed third_party/xterm/xterm.js
var AppXtermScript []byte

//go:embed third_party/xterm/xterm.css
var AppXtermStyle []byte

//go:embed third_party/xterm/addon-fit.js
var AppXtermFit []byte

// AppXtermAddons are the terminal's other add-ons: the GPU's drawing,
// search, Unicode 11's widths, links, and pictures.
//
//go:embed third_party/xterm/addon-webgl.js
var AppXtermWebgl []byte

//go:embed third_party/xterm/addon-search.js
var AppXtermSearch []byte

//go:embed third_party/xterm/addon-unicode11.js
var AppXtermUnicode11 []byte

//go:embed third_party/xterm/addon-web-links.js
var AppXtermWebLinks []byte

//go:embed third_party/xterm/addon-image.js
var AppXtermImage []byte

// AppDocsPageSource and AppDocsCSS are the app's docs page; AppDocsPele draws its diagrams.
//
//go:embed helper/docs/page.html
var AppDocsPageSource string

//go:embed helper/docs/docs.css
var AppDocsCSS string

//go:embed third_party/pele/pele.js
var AppDocsPele []byte

// AppHelperSource is the helper on the app's pages, with the finder and screenshot scripts it loads.
//
//go:embed helper/helper.js
var AppHelperSource []byte

// AppHandsSource reads an app's page for the voice, and uses it; the helper
// loads it when that is asked.
//
//go:embed helper/hands.js
var AppHandsSource []byte

//go:embed third_party/finder/finder.js
var AppFinderSource []byte

//go:embed third_party/modern-screenshot/modern-screenshot.js
var AppSnapSource []byte

// AppLeadPluginManifest and AppLeadPluginSource are the lead's Hermes plugin; AppLeadAck* is its hook that acknowledges DMs.
//
//go:embed helper/hermes/plugin.yaml
var AppLeadPluginManifest []byte

//go:embed helper/hermes/__init__.py
var AppLeadPluginSource []byte

//go:embed helper/hermes/hooks/dm-ack/HOOK.yaml
var AppLeadAckManifest []byte

//go:embed helper/hermes/hooks/dm-ack/handler.py
var AppLeadAckSource []byte

// BuiltinTemplateFiles are the project templates behind hi init.
//
//go:embed all:templates
var BuiltinTemplateFiles embed.FS

// ChatPage is the chat's page, built from helper/chat (React, on
// assistant-ui) by helper/chat/build.mjs, with the texts of the licences
// of what is in it (third_party/chat).
//
//go:embed helper/chat/dist
var ChatPage embed.FS

// ChatProblemsSource tells the chat's page what goes wrong on the page of
// an app beside it.
//
//go:embed helper/chat/problems.js
var ChatProblemsSource []byte

// The voice of the chat's page and the dev page (Talk): its bar and its
// sound, and what reads the microphone, in a thread of its own.
//
//go:embed helper/talk/talk.js
var TalkScript []byte

//go:embed helper/talk/talk-mic.js
var TalkMicScript []byte

// AgencyPageHTML, AgencyPageScript and AgencyPageStyle are the agencies'
// page (hi server agency), which loads the dev page's stylesheet too.
//
//go:embed helper/agency/page.html
var AgencyPageHTML []byte

//go:embed helper/agency/agency.js
var AgencyPageScript []byte

//go:embed helper/agency/agency.css
var AgencyPageStyle []byte
