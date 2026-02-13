---
name: xlsx
description: "Use this skill any time a .xlsx or .csv file is involved — as input, output, or both. This includes: creating Excel spreadsheets with formatting; reading or analyzing spreadsheet data; adding charts, formulas, or conditional formatting; converting between CSV and XLSX. Trigger whenever the user mentions 'spreadsheet', 'Excel', 'XLSX', 'CSV', or references a .xlsx/.csv filename."
---

# XLSX Skill

## Quick Reference

| Task | Method |
|------|--------|
| Read/extract text | `python3 -m markitdown spreadsheet.xlsx` |
| Create from scratch | Use openpyxl — see [Creating Spreadsheets](#creating-spreadsheets) |
| Edit existing | Use openpyxl — see [Editing Spreadsheets](#editing-spreadsheets) |
| Add charts | Use openpyxl charts — see [Adding Charts](#adding-charts) |
| CSV ↔ XLSX | Use openpyxl or pandas — see [CSV Conversion](#csv-conversion) |

## Dependencies

Install these if not already available:

```bash
# Python packages
pip3 install --user "markitdown[xlsx]" openpyxl
```

## Reading Content

```bash
# Extract text/data as markdown
python3 -m markitdown spreadsheet.xlsx
```

## Creating Spreadsheets

Use **openpyxl** for creating Excel files:

```python
from openpyxl import Workbook
from openpyxl.styles import Font, PatternFill, Alignment, Border, Side
from openpyxl.utils import get_column_letter

wb = Workbook()
ws = wb.active
ws.title = "Report"

# --- Styles ---
header_font = Font(name="Calibri", size=12, bold=True, color="FFFFFF")
header_fill = PatternFill(start_color="1E2761", end_color="1E2761", fill_type="solid")
header_align = Alignment(horizontal="center", vertical="center")
thin_border = Border(
    left=Side(style="thin"),
    right=Side(style="thin"),
    top=Side(style="thin"),
    bottom=Side(style="thin"),
)

# --- Header Row ---
headers = ["Name", "Category", "Value", "Status"]
for col, header in enumerate(headers, 1):
    cell = ws.cell(row=1, column=col, value=header)
    cell.font = header_font
    cell.fill = header_fill
    cell.alignment = header_align
    cell.border = thin_border

# --- Data Rows ---
data = [
    ["Item A", "Category 1", 1500, "Active"],
    ["Item B", "Category 2", 2300, "Active"],
    ["Item C", "Category 1", 800, "Inactive"],
]
for row_idx, row_data in enumerate(data, 2):
    for col_idx, value in enumerate(row_data, 1):
        cell = ws.cell(row=row_idx, column=col_idx, value=value)
        cell.border = thin_border
        if col_idx == 3:  # Number column
            cell.number_format = "#,##0"

# --- Column widths ---
for col in range(1, len(headers) + 1):
    ws.column_dimensions[get_column_letter(col)].width = 18

# --- Formulas ---
ws.cell(row=len(data) + 2, column=2, value="Total:")
ws.cell(row=len(data) + 2, column=3, value=f"=SUM(C2:C{len(data) + 1})")
ws.cell(row=len(data) + 2, column=3).font = Font(bold=True)
ws.cell(row=len(data) + 2, column=3).number_format = "#,##0"

# --- Freeze header ---
ws.freeze_panes = "A2"

# --- Auto filter ---
ws.auto_filter.ref = f"A1:D{len(data) + 1}"

wb.save("output.xlsx")
print("Created output.xlsx")
```

## Editing Spreadsheets

```python
from openpyxl import load_workbook

wb = load_workbook("existing.xlsx")
ws = wb.active

# Read cell
print(ws["A1"].value)

# Write cell
ws["A1"] = "New Value"

# Iterate rows
for row in ws.iter_rows(min_row=2, values_only=True):
    print(row)

wb.save("modified.xlsx")
```

## Adding Charts

```python
from openpyxl import Workbook
from openpyxl.chart import BarChart, PieChart, LineChart, Reference

wb = Workbook()
ws = wb.active

# Sample data
ws.append(["Month", "Sales", "Expenses"])
ws.append(["Jan", 5000, 3000])
ws.append(["Feb", 7000, 3500])
ws.append(["Mar", 6500, 4000])
ws.append(["Apr", 8000, 3800])

# --- Bar Chart ---
chart = BarChart()
chart.title = "Monthly Performance"
chart.x_axis.title = "Month"
chart.y_axis.title = "Amount"
chart.width = 18
chart.height = 12

data = Reference(ws, min_col=2, max_col=3, min_row=1, max_row=5)
cats = Reference(ws, min_col=1, min_row=2, max_row=5)
chart.add_data(data, titles_from_data=True)
chart.set_categories(cats)
ws.add_chart(chart, "F2")

# --- Pie Chart (on a new sheet) ---
ws2 = wb.create_sheet("Pie Chart")
ws2.append(["Category", "Value"])
ws2.append(["A", 40])
ws2.append(["B", 30])
ws2.append(["C", 20])
ws2.append(["D", 10])

pie = PieChart()
pie.title = "Distribution"
pie_data = Reference(ws2, min_col=2, min_row=1, max_row=5)
pie_cats = Reference(ws2, min_col=1, min_row=2, max_row=5)
pie.add_data(pie_data, titles_from_data=True)
pie.set_categories(pie_cats)
ws2.add_chart(pie, "D2")

wb.save("charts.xlsx")
print("Created charts.xlsx")
```

## CSV Conversion

### CSV → XLSX

```python
import csv
from openpyxl import Workbook

wb = Workbook()
ws = wb.active

with open("data.csv", "r") as f:
    reader = csv.reader(f)
    for row in reader:
        ws.append(row)

wb.save("data.xlsx")
```

### XLSX → CSV

```python
import csv
from openpyxl import load_workbook

wb = load_workbook("data.xlsx")
ws = wb.active

with open("data.csv", "w", newline="") as f:
    writer = csv.writer(f)
    for row in ws.iter_rows(values_only=True):
        writer.writerow(row)
```

## Conditional Formatting

```python
from openpyxl.formatting.rule import CellIsRule
from openpyxl.styles import Font, PatternFill

# Highlight cells > 5000 in green
green_fill = PatternFill(start_color="C6EFCE", end_color="C6EFCE", fill_type="solid")
ws.conditional_formatting.add(
    "C2:C100",
    CellIsRule(operator="greaterThan", formula=["5000"], fill=green_fill)
)

# Highlight cells < 1000 in red
red_fill = PatternFill(start_color="FFC7CE", end_color="FFC7CE", fill_type="solid")
ws.conditional_formatting.add(
    "C2:C100",
    CellIsRule(operator="lessThan", formula=["1000"], fill=red_fill)
)
```

## QA Checklist

1. **Data check**: `python3 -m markitdown output.xlsx` — verify all data is present
2. **Formula check**: Open and verify formulas calculate correctly
3. **Formatting**: Verify headers, number formats, column widths
4. **Charts**: If charts are included, verify they display correct data
