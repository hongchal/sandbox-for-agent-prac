#!/usr/bin/env node
/**
 * md_to_pptx.js — Convert a structured Markdown file into a styled PPTX presentation.
 *
 * Usage:
 *   node md_to_pptx.js <input.md> [output.pptx]
 *
 * Markdown Format:
 *   # Presentation Title              → Title slide (full-color background)
 *   ## Slide Title                    → Default content slide (bullets)
 *   ## Slide Title {layout: stats}    → Stats/KPI layout (number: description)
 *   ## Slide Title {layout: two-column} → Two-column layout (LEFT:/RIGHT:)
 *   ## Slide Title {layout: timeline} → Timeline layout (numbered items)
 *   ## Slide Title {layout: quote}    → Quote slide (first bullet = quote)
 *   ## Slide Title {layout: section}  → Section divider (full-color, like title)
 *   - Bullet point                    → Bullet list item
 *   > Speaker note                    → Ignored (speaker notes)
 *   ---                               → Explicit slide break
 *
 *   YAML frontmatter (optional):
 *   ---
 *   theme: midnight|forest|coral|charcoal|teal
 *   author: Name
 *   ---
 */

const fs = require("fs");
const path = require("path");

// ── Color themes ──
const THEMES = {
  midnight: { primary: "1E2761", secondary: "CADCFC", accent: "FFFFFF", text: "333333", bg: "FFFFFF", highlight: "4A69BD" },
  forest:   { primary: "2C5F2D", secondary: "97BC62", accent: "F5F5F5", text: "333333", bg: "FFFFFF", highlight: "6AB04C" },
  coral:    { primary: "F96167", secondary: "F9E795", accent: "FFFFFF", text: "333333", bg: "FFFFFF", highlight: "F97F51" },
  charcoal: { primary: "36454F", secondary: "E8E8E8", accent: "FFFFFF", text: "333333", bg: "FFFFFF", highlight: "7F8C8D" },
  teal:     { primary: "028090", secondary: "00A896", accent: "FFFFFF", text: "333333", bg: "FFFFFF", highlight: "02C39A" },
};

// ── Parse arguments ──
const args = process.argv.slice(2);
if (args.length < 1) {
  console.error("Usage: node md_to_pptx.js <input.md> [output.pptx]");
  process.exit(1);
}
const inputFile = args[0];
const outputFile = args[1] || inputFile.replace(/\.md$/i, ".pptx");
const raw = fs.readFileSync(inputFile, "utf-8");

// ── Extract frontmatter ──
let themeName = "midnight";
let author = "Sandbox Agent";
let body = raw;
const fmMatch = raw.match(/^---\s*\n([\s\S]*?)\n---\s*\n/);
if (fmMatch) {
  const fm = fmMatch[1];
  const t = fm.match(/theme:\s*(\w+)/);
  const a = fm.match(/author:\s*(.+)/);
  if (t) themeName = t[1].toLowerCase();
  if (a) author = a[1].trim();
  body = raw.slice(fmMatch[0].length);
}
const T = THEMES[themeName] || THEMES.midnight;

// ── Parse slides ──
const slides = [];
let cur = null;

for (const line of body.split("\n")) {
  const trimmed = line.trim();

  // Title slide: # Heading
  if (/^# /.test(trimmed) && !trimmed.startsWith("## ")) {
    cur = { type: "title", title: trimmed.replace(/^# /, ""), items: [] };
    slides.push(cur);
    continue;
  }

  // Content slide: ## Heading {layout: xxx}
  if (/^## /.test(trimmed)) {
    const layoutMatch = trimmed.match(/\{layout:\s*(\w[\w-]*)\}/);
    const layout = layoutMatch ? layoutMatch[1] : "bullets";
    const title = trimmed.replace(/^## /, "").replace(/\s*\{layout:.*?\}/, "").trim();
    cur = { type: layout, title, items: [], left: [], right: [] };
    slides.push(cur);
    continue;
  }

  if (trimmed === "---") { cur = null; continue; }
  if (!trimmed || trimmed.startsWith(">")) continue;
  if (!cur) continue;

  // Two-column markers
  if (trimmed === "LEFT:") { cur._side = "left"; continue; }
  if (trimmed === "RIGHT:") { cur._side = "right"; continue; }

  const text = trimmed.replace(/^[-*] /, "");

  if (cur._side === "left") cur.left.push(text);
  else if (cur._side === "right") cur.right.push(text);
  else cur.items.push(text);
}

if (slides.length === 0) {
  console.error("Error: No slides found. Use # for title, ## for slide headings.");
  process.exit(1);
}

// ── Load pptxgenjs ──
let pptxgen;
try {
  pptxgen = require("pptxgenjs");
} catch {
  console.error("Installing pptxgenjs...");
  const { execSync } = require("child_process");
  try { execSync("npm install -g pptxgenjs 2>&1", { stdio: "pipe" }); } catch {}
  const root = execSync("npm root -g", { encoding: "utf-8" }).trim();
  pptxgen = require(path.join(root, "pptxgenjs"));
}

const pres = new pptxgen();
pres.author = author;
pres.subject = slides[0]?.title || "Presentation";
pres.layout = "LAYOUT_WIDE"; // 13.33 x 7.5 inches

// ── Slide number helper ──
let slideNum = 0;
function addSlideNumber(slide) {
  slideNum++;
  if (slideNum > 1) {
    slide.addText(String(slideNum), {
      x: 9.3, y: 6.9, w: 0.5, h: 0.4,
      fontSize: 9, color: "999999", align: "right",
    });
  }
}

// ── Render each slide ──
for (const s of slides) {
  const slide = pres.addSlide();

  // ━━ Title / Section slide ━━
  if (s.type === "title" || s.type === "section") {
    slide.background = { color: T.primary };
    slide.addText(s.title, {
      x: 1, y: 1.5, w: 11.33, h: 2,
      fontSize: s.type === "title" ? 40 : 36,
      bold: true, color: T.accent, align: "center", fontFace: "Arial",
    });
    if (s.items.length > 0) {
      slide.addText(s.items.join("\n"), {
        x: 2, y: 4, w: 9.33, h: 1.5,
        fontSize: 18, color: T.secondary, align: "center", fontFace: "Arial",
      });
    }
    // Decorative bar
    slide.addShape(pres.ShapeType.rect, {
      x: 4, y: 3.6, w: 5.33, h: 0.06, fill: { color: T.secondary },
    });
    addSlideNumber(slide);
    continue;
  }

  // ━━ Common: title bar ━━
  slide.addShape(pres.ShapeType.rect, {
    x: 0, y: 0, w: 13.33, h: 1.1, fill: { color: T.primary },
  });
  slide.addText(s.title, {
    x: 0.6, y: 0.15, w: 12, h: 0.8,
    fontSize: 26, bold: true, color: T.accent, fontFace: "Arial",
  });
  // Bottom accent line
  slide.addShape(pres.ShapeType.rect, {
    x: 0, y: 7.1, w: 13.33, h: 0.04, fill: { color: T.secondary },
  });

  // ━━ Stats / KPI layout ━━
  if (s.type === "stats") {
    const stats = s.items.map(item => {
      const m = item.match(/^(.+?):\s*(.+)$/);
      return m ? { value: m[1].trim(), label: m[2].trim() } : { value: item, label: "" };
    });
    const cols = Math.min(stats.length, 4);
    const colW = 11.33 / cols;
    const startX = 1;
    stats.forEach((st, i) => {
      if (i >= 4) return; // max 4 stats
      const cx = startX + i * colW;
      // Stat value (large)
      slide.addText(st.value, {
        x: cx, y: 1.8, w: colW - 0.5, h: 1.5,
        fontSize: 44, bold: true, color: T.primary, align: "center", fontFace: "Arial",
      });
      // Stat label
      slide.addText(st.label, {
        x: cx, y: 3.5, w: colW - 0.5, h: 1,
        fontSize: 14, color: T.text, align: "center", fontFace: "Arial",
      });
      // Divider between stats
      if (i < cols - 1) {
        slide.addShape(pres.ShapeType.rect, {
          x: cx + colW - 0.3, y: 2, w: 0.02, h: 2.5, fill: { color: T.secondary },
        });
      }
    });
    addSlideNumber(slide);
    continue;
  }

  // ━━ Two-column layout ━━
  if (s.type === "two-column") {
    const makeBullets = (arr) => arr.map(b => ({
      text: b, options: { fontSize: 15, color: T.text, bullet: { code: "2022" }, spacing: { before: 6, after: 4 } },
    }));
    // Left column
    slide.addShape(pres.ShapeType.rect, {
      x: 0.5, y: 1.3, w: 5.8, h: 0.4, fill: { color: T.primary }, rectRadius: 0.05,
    });
    slide.addText("", {
      // left column header placeholder
      x: 0.7, y: 1.32, w: 5.4, h: 0.35, fontSize: 13, bold: true, color: T.accent,
    });
    if (s.left.length > 0) {
      slide.addText(makeBullets(s.left), {
        x: 0.7, y: 1.9, w: 5.5, h: 4.5, valign: "top", fontFace: "Arial",
      });
    }
    // Right column
    slide.addShape(pres.ShapeType.rect, {
      x: 7, y: 1.3, w: 5.8, h: 0.4, fill: { color: T.highlight }, rectRadius: 0.05,
    });
    if (s.right.length > 0) {
      slide.addText(makeBullets(s.right), {
        x: 7.2, y: 1.9, w: 5.5, h: 4.5, valign: "top", fontFace: "Arial",
      });
    }
    // Vertical divider
    slide.addShape(pres.ShapeType.rect, {
      x: 6.55, y: 1.5, w: 0.02, h: 4.5, fill: { color: T.secondary },
    });
    addSlideNumber(slide);
    continue;
  }

  // ━━ Timeline layout ━━
  if (s.type === "timeline") {
    const items = s.items.slice(0, 5); // max 5 timeline items
    const stepW = 11.33 / items.length;
    // Horizontal line
    slide.addShape(pres.ShapeType.rect, {
      x: 1, y: 3.2, w: 11.33, h: 0.04, fill: { color: T.primary },
    });
    items.forEach((item, i) => {
      const cx = 1 + i * stepW + stepW / 2;
      // Circle marker
      slide.addShape(pres.ShapeType.ellipse, {
        x: cx - 0.25, y: 2.95, w: 0.5, h: 0.5, fill: { color: T.primary },
      });
      // Step number
      slide.addText(String(i + 1), {
        x: cx - 0.25, y: 2.95, w: 0.5, h: 0.5,
        fontSize: 14, bold: true, color: T.accent, align: "center", valign: "middle",
      });
      // Item text (alternating above/below)
      const yPos = i % 2 === 0 ? 1.5 : 3.8;
      slide.addText(item, {
        x: cx - stepW / 2 + 0.1, y: yPos, w: stepW - 0.2, h: 1.2,
        fontSize: 12, color: T.text, align: "center", fontFace: "Arial",
        valign: i % 2 === 0 ? "bottom" : "top",
      });
    });
    addSlideNumber(slide);
    continue;
  }

  // ━━ Quote layout ━━
  if (s.type === "quote") {
    const quote = s.items[0] || "";
    const attribution = s.items[1] || "";
    slide.addText(`"${quote}"`, {
      x: 1.5, y: 1.8, w: 10.33, h: 3,
      fontSize: 28, italic: true, color: T.primary, align: "center",
      fontFace: "Georgia", valign: "middle",
    });
    if (attribution) {
      slide.addText(`— ${attribution}`, {
        x: 1.5, y: 5, w: 10.33, h: 0.8,
        fontSize: 16, color: T.highlight, align: "center", fontFace: "Arial",
      });
    }
    // Decorative quotes shape
    slide.addText("\u201C", {
      x: 0.5, y: 1.2, w: 1, h: 1,
      fontSize: 72, color: T.secondary, fontFace: "Georgia",
    });
    addSlideNumber(slide);
    continue;
  }

  // ━━ Default bullets layout ━━
  if (s.items.length > 0) {
    const bulletObjs = s.items.map(b => ({
      text: b.replace(/\*\*(.+?)\*\*/g, "$1"),
      options: {
        fontSize: 16, color: T.text,
        bullet: { code: "2022" },
        spacing: { before: 8, after: 4 },
      },
    }));
    slide.addText(bulletObjs, {
      x: 0.8, y: 1.5, w: 11.73, h: 5,
      valign: "top", fontFace: "Arial",
    });
  }

  addSlideNumber(slide);
}

// ── Save ──
pres.writeFile({ fileName: outputFile })
  .then(() => console.log(`✅ Created: ${outputFile} (${slides.length} slides, theme: ${themeName})`))
  .catch(err => { console.error("Failed:", err); process.exit(1); });
