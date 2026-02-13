---
name: pptx
description: "Use this skill any time a .pptx file is involved — as input, output, or both. This includes: creating slide decks, pitch decks, or presentations; reading or extracting text from .pptx files; editing or updating existing presentations. Trigger whenever the user mentions 'deck', 'slides', 'presentation', or references a .pptx filename."
---

# PPTX Skill

## Quick Reference

| Task | Method |
|------|--------|
| Read/analyze content | `python3 -m markitdown presentation.pptx` |
| **Create from scratch** | **MD → PPTX 변환 (권장)** — see [Creating from Scratch](#creating-from-scratch) |
| Edit existing | Unpack → modify XML → repack — see [Editing Workflow](#editing-workflow) |
| Convert to images | LibreOffice + pdftoppm — see [Converting to Images](#converting-to-images) |

## Dependencies

Install these if not already available:

```bash
# Python packages
pip3 install --user "markitdown[pptx]" python-pptx Pillow

# Node.js packages
npm install -g pptxgenjs

# System packages (requires sudo)
sudo apt-get update && sudo apt-get install -y libreoffice-impress poppler-utils
```

## Reading Content

```bash
# Extract text from a presentation
python3 -m markitdown presentation.pptx

# Convert to images for visual inspection
python3 /workspace/.skills/pptx/scripts/thumbnail.py presentation.pptx
```

## Creating from Scratch

### ✅ 권장 방법: MD 파일 → PPTX 자동 변환

**가장 쉽고 안정적인 방법.** Markdown 파일에 내용을 기획한 뒤 변환 스크립트로 PPTX를 생성합니다.

**Step 1**: 내용을 Markdown으로 작성 (`write_file`):

```markdown
---
theme: coral
---
# AI 기술 동향 보고서

## 1. 서론
- AI 시장이 빠르게 성장하고 있습니다
- 기업의 AI 도입률이 급격히 증가

## 핵심 지표 {layout: stats}
- $190B: 2025년 시장 규모
- 45%: 연간 성장률
- 72%: 기업 도입률

## 기존 vs AI 방식 {layout: two-column}
LEFT:
- 수동 데이터 분석
- 주 단위 보고서
- 제한된 인사이트
RIGHT:
- 실시간 AI 분석
- 자동 대시보드
- 예측 기반 의사결정

## 도입 로드맵 {layout: timeline}
- 현황 분석
- 파일럿 프로젝트
- 본격 도입
- 최적화
- 확장

## {layout: quote}
- AI는 전기와 같다. 모든 산업을 변화시킬 것이다.
- Andrew Ng

## 결론 {layout: section}
- 선제적 AI 투자가 경쟁력의 핵심

## 다음 단계
- Q1: AI 전략 수립
- Q2: 파일럿 프로젝트 시작
- Q3: 성과 측정 및 확장 결정
```

**마크다운 문법:**
- `#` = 타이틀 슬라이드 (배경색 적용)
- `##` = 기본 불렛 슬라이드
- `## 제목 {layout: stats}` = KPI/숫자 강조 (형식: `숫자: 설명`)
- `## 제목 {layout: two-column}` = 2단 비교 (`LEFT:` / `RIGHT:` 구분)
- `## 제목 {layout: timeline}` = 타임라인 (순서대로 나열)
- `## 제목 {layout: quote}` = 인용문 (첫 번째 항목 = 인용, 두 번째 = 출처)
- `## 제목 {layout: section}` = 섹션 구분 (배경색 적용)
- `- ` = 불렛 포인트
- `theme:` = 색상 테마 (`midnight`, `forest`, `coral`, `charcoal`, `teal`)

**Step 2**: 변환 실행 (`shell`):

```bash
node /workspace/.skills/pptx/scripts/md_to_pptx.js slides.md output.pptx
```

끝! PPTX가 자동으로 생성됩니다.

### 대안: pptxgenjs로 직접 작성

MD 변환으로 부족한 경우 (차트, 이미지, 복잡한 레이아웃 필요 시), pptxgenjs 스크립트를 직접 작성합니다.
단, **반드시 점진적으로 빌드**하세요:

1. `write_file` — 짧은 기본 틀 (import + 마커 + save 로직, ~10줄)
2. `insert_after` — 슬라이드 1개씩 추가 (각 ~10줄)
3. 반복 — 모든 슬라이드 추가 후 실행

절대 전체 스크립트를 한 번에 쓰지 마세요.

### Design Guidelines

- **Pick a bold color palette** specific to the topic. Don't default to generic blue.
- **Every slide needs a visual element** — icon, chart, shape, or image. No text-only slides.
- **Vary layouts** across slides — two-column, icon grids, stat callouts, timelines.
- **Typography**: Titles 36-44pt bold, body 14-16pt, captions 10-12pt.
- **Spacing**: 0.5" minimum margins, 0.3-0.5" between content blocks.

### Color Palettes (choose one that fits the topic)

| Theme | Primary | Secondary | Accent |
|-------|---------|-----------|--------|
| Midnight Executive | `1E2761` | `CADCFC` | `FFFFFF` |
| Forest & Moss | `2C5F2D` | `97BC62` | `F5F5F5` |
| Coral Energy | `F96167` | `F9E795` | `2F3C7E` |
| Charcoal Minimal | `36454F` | `F2F2F2` | `212121` |
| Teal Trust | `028090` | `00A896` | `02C39A` |

## Editing Workflow

For modifying existing .pptx files:

1. **Unpack**: `python3 /workspace/.skills/pptx/scripts/unpack.py input.pptx unpacked/`
2. **Inspect**: Browse `unpacked/ppt/slides/` for slide XML
3. **Modify**: Edit XML content or use python-pptx
4. **Repack**: `python3 /workspace/.skills/pptx/scripts/pack.py unpacked/ output.pptx`

### Using python-pptx for edits

```python
from pptx import Presentation

prs = Presentation("input.pptx")
for slide in prs.slides:
    for shape in slide.shapes:
        if shape.has_text_frame:
            for para in shape.text_frame.paragraphs:
                print(para.text)  # Read
                # para.text = "New text"  # Modify
prs.save("output.pptx")
```

## Converting to Images

```bash
# Convert PPTX → PDF → JPEG images
python3 /workspace/.skills/pptx/scripts/to_images.py output.pptx

# This creates slide-01.jpg, slide-02.jpg, etc.
```

## QA Checklist

After creating/editing a presentation:

1. **Content QA**: `python3 -m markitdown output.pptx` — check for missing content, typos
2. **Visual QA**: Convert to images and inspect each slide
3. **Layout check**: Verify no overlapping elements, consistent spacing, readable text
4. **Fix and re-verify**: One fix often creates another problem — always re-check
