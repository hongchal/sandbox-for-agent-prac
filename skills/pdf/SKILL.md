---
name: pdf
description: "Use this skill any time a .pdf file is involved — as input, output, or both. This includes: creating PDF reports or documents; reading, parsing, or extracting text from PDFs; merging or splitting PDF files; converting other formats to PDF. Trigger whenever the user mentions 'PDF' or references a .pdf filename."
---

# PDF Skill

## Quick Reference

| Task | Method |
|------|--------|
| Read/extract text | `python3 -m markitdown document.pdf` |
| Create from scratch | Use reportlab — see [Creating PDFs](#creating-pdfs) |
| Convert from DOCX/PPTX | LibreOffice — see [Converting to PDF](#converting-to-pdf) |
| Merge PDFs | Use PyPDF2 — see [Merging PDFs](#merging-pdfs) |
| Extract pages | Use PyPDF2 — see [Extracting Pages](#extracting-pages) |
| Convert to images | pdftoppm — see [PDF to Images](#pdf-to-images) |

## Dependencies

Install these if not already available:

```bash
# Python packages
pip3 install --user "markitdown[pdf]" reportlab PyPDF2 Pillow

# System packages
sudo apt-get update && sudo apt-get install -y poppler-utils libreoffice-writer
```

## Reading Content

```bash
# Extract text as markdown
python3 -m markitdown document.pdf
```

## Creating PDFs

Use **reportlab** for creating PDFs from scratch:

```python
from reportlab.lib.pagesizes import A4, letter
from reportlab.lib.units import cm, inch
from reportlab.lib.colors import HexColor
from reportlab.lib.styles import getSampleStyleSheet, ParagraphStyle
from reportlab.platypus import SimpleDocTemplate, Paragraph, Spacer, Table, TableStyle, PageBreak
from reportlab.lib.enums import TA_CENTER, TA_LEFT

# Create document
doc = SimpleDocTemplate("output.pdf", pagesize=A4,
                        leftMargin=2*cm, rightMargin=2*cm,
                        topMargin=2*cm, bottomMargin=2*cm)

styles = getSampleStyleSheet()

# Custom styles
title_style = ParagraphStyle(
    "CustomTitle", parent=styles["Title"],
    fontSize=28, textColor=HexColor("#1E2761"),
    spaceAfter=20
)
heading_style = ParagraphStyle(
    "CustomHeading", parent=styles["Heading1"],
    fontSize=18, textColor=HexColor("#1E2761"),
    spaceBefore=16, spaceAfter=8
)
body_style = ParagraphStyle(
    "CustomBody", parent=styles["Normal"],
    fontSize=11, leading=16, spaceAfter=8
)

# Build content
content = []

# Title
content.append(Paragraph("Report Title", title_style))
content.append(Spacer(1, 20))

# Section
content.append(Paragraph("1. Introduction", heading_style))
content.append(Paragraph("This is the introduction paragraph.", body_style))

# Table
data = [
    ["Header A", "Header B", "Header C"],
    ["Data 1", "Data 2", "Data 3"],
    ["Data 4", "Data 5", "Data 6"],
]
table = Table(data, colWidths=[5*cm, 5*cm, 5*cm])
table.setStyle(TableStyle([
    ("BACKGROUND", (0, 0), (-1, 0), HexColor("#1E2761")),
    ("TEXTCOLOR", (0, 0), (-1, 0), HexColor("#FFFFFF")),
    ("FONTSIZE", (0, 0), (-1, 0), 12),
    ("FONTSIZE", (0, 1), (-1, -1), 10),
    ("GRID", (0, 0), (-1, -1), 0.5, HexColor("#CCCCCC")),
    ("ROWBACKGROUNDS", (0, 1), (-1, -1), [HexColor("#F5F5F5"), HexColor("#FFFFFF")]),
    ("ALIGN", (0, 0), (-1, -1), "CENTER"),
    ("VALIGN", (0, 0), (-1, -1), "MIDDLE"),
    ("TOPPADDING", (0, 0), (-1, -1), 6),
    ("BOTTOMPADDING", (0, 0), (-1, -1), 6),
]))
content.append(table)

# Page break
content.append(PageBreak())
content.append(Paragraph("2. Next Section", heading_style))

# Build PDF
doc.build(content)
print("Created output.pdf")
```

## Converting to PDF

```bash
# From DOCX
soffice --headless --convert-to pdf --outdir . document.docx

# From PPTX
soffice --headless --convert-to pdf --outdir . presentation.pptx

# From HTML
soffice --headless --convert-to pdf --outdir . page.html
```

## Merging PDFs

```python
from PyPDF2 import PdfMerger

merger = PdfMerger()
merger.append("file1.pdf")
merger.append("file2.pdf")
merger.append("file3.pdf")
merger.write("merged.pdf")
merger.close()
print("Created merged.pdf")
```

## Extracting Pages

```python
from PyPDF2 import PdfReader, PdfWriter

reader = PdfReader("input.pdf")
writer = PdfWriter()

# Extract pages 1-3 (0-indexed)
for page_num in range(0, 3):
    writer.add_page(reader.pages[page_num])

writer.write("extracted.pdf")
print(f"Extracted {len(writer.pages)} pages to extracted.pdf")
```

## PDF to Images

```bash
# Convert all pages to JPEG
pdftoppm -jpeg -r 150 document.pdf page

# Convert specific page (page 3)
pdftoppm -jpeg -r 150 -f 3 -l 3 document.pdf page
```

Or use the helper script:

```bash
python3 /workspace/.skills/pdf/scripts/to_images.py document.pdf
```

## QA Checklist

1. **Content check**: `python3 -m markitdown output.pdf` — verify text content
2. **Visual check**: Convert to images and inspect layout
3. **Page count**: Verify correct number of pages
4. **Links**: If the PDF contains links, test them
