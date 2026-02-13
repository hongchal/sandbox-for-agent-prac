---
name: docx
description: "Use this skill any time a .docx file is involved — as input, output, or both. This includes: creating Word documents, reports, proposals, or memos; reading or extracting text from .docx files; editing or formatting existing documents. Trigger whenever the user mentions 'document', 'Word', 'report', or references a .docx filename."
---

# DOCX Skill

## Quick Reference

| Task | Method |
|------|--------|
| Read/extract text | `python3 -m markitdown document.docx` |
| Create from scratch | Use python-docx — see [Creating Documents](#creating-documents) |
| Edit existing | Use python-docx — see [Editing Documents](#editing-documents) |
| Convert to PDF | LibreOffice — see [Converting to PDF](#converting-to-pdf) |

## Dependencies

Install these if not already available:

```bash
# Python packages
pip3 install --user "markitdown[docx]" python-docx Pillow

# System packages (for PDF conversion)
sudo apt-get update && sudo apt-get install -y libreoffice-writer
```

## Reading Content

```bash
# Extract text as markdown
python3 -m markitdown document.docx
```

## Creating Documents

Use **python-docx** to create Word documents programmatically:

```python
from docx import Document
from docx.shared import Inches, Pt, Cm, RGBColor
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.enum.table import WD_TABLE_ALIGNMENT

doc = Document()

# --- Document metadata ---
doc.core_properties.author = "Sandbox Agent"

# --- Title ---
title = doc.add_heading("Document Title", level=0)
title.alignment = WD_ALIGN_PARAGRAPH.CENTER

# --- Paragraph with formatting ---
para = doc.add_paragraph()
run = para.add_run("Bold and colored text")
run.bold = True
run.font.color.rgb = RGBColor(0x1E, 0x27, 0x61)
run.font.size = Pt(14)

# --- Bullet list ---
doc.add_paragraph("First item", style="List Bullet")
doc.add_paragraph("Second item", style="List Bullet")

# --- Table ---
table = doc.add_table(rows=3, cols=3)
table.style = "Light Grid Accent 1"
# Header row
for i, text in enumerate(["Column A", "Column B", "Column C"]):
    table.rows[0].cells[i].text = text
# Data rows
for row_idx in range(1, 3):
    for col_idx in range(3):
        table.rows[row_idx].cells[col_idx].text = f"Data {row_idx}-{col_idx}"

# --- Image ---
# doc.add_picture("image.png", width=Inches(4))

# --- Page break ---
doc.add_page_break()

# --- Save ---
doc.save("output.docx")
print("Created output.docx")
```

### Available Heading Styles

- `Heading 1` through `Heading 9`
- `Title`, `Subtitle`

### Available List Styles

- `List Bullet`, `List Bullet 2`, `List Bullet 3`
- `List Number`, `List Number 2`, `List Number 3`

## Editing Documents

```python
from docx import Document

doc = Document("existing.docx")

# Iterate paragraphs
for para in doc.paragraphs:
    if "old text" in para.text:
        # Replace text while preserving formatting
        for run in para.runs:
            run.text = run.text.replace("old text", "new text")

# Iterate tables
for table in doc.tables:
    for row in table.rows:
        for cell in row.cells:
            print(cell.text)

doc.save("modified.docx")
```

## Converting to PDF

```bash
# DOCX → PDF via LibreOffice
soffice --headless --convert-to pdf --outdir . document.docx
```

Or use the helper script:

```bash
python3 /workspace/.skills/docx/scripts/to_pdf.py document.docx
```

## Formatting Tips

- **Margins**: Default is 1 inch. Change via `doc.sections[0].left_margin = Cm(2.5)`
- **Page size**: `section.page_width = Cm(21)`, `section.page_height = Cm(29.7)` for A4
- **Headers/Footers**: `section.header.paragraphs[0].text = "Header Text"`
- **Columns**: Not directly supported by python-docx; use section XML manipulation
- **Table of Contents**: Insert a field code via XML; LibreOffice can update it on PDF conversion

## QA Checklist

1. **Content check**: `python3 -m markitdown output.docx` — verify all content is present
2. **Visual check**: Convert to PDF and review layout
3. **Formatting**: Verify headings, lists, tables render correctly
4. **Page breaks**: Ensure content flows naturally across pages
