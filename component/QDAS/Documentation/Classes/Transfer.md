# Transfer

`cs.QDAS.Transfer.new(target)` reads and writes Q-DAS ASCII Transfer Format files
through the bundled `qdas-cli` executable. `target` may be omitted on macOS; on
Windows pass `"Windows-x64"`.

| Method | `result.value` |
| --- | --- |
| `read(input; options)` | `{protocol, document, encoding, diagnostics}` |
| `inspect(input; options)` | Same, with empty `measurements`; `measurementCount` is kept |
| `write(document; output; options)` | `{protocol, layout, encoding, bytes, characteristics, measurements}` |
| `capabilities()` | Encodings, layouts, known value fields and compact line order |
| `systemDateOrder()` | Returns Text, not an Object: `dmy`, `mdy` or `ymd` from the regional settings |
| `version()` | `{protocol:1,version:"21.0.1"}` |

`input` and `output` are `4D.File` or Text. Prefer `4D.File`: a relative Text path
resolves in the executable's folder, not in the host.

| Option | Methods | Meaning |
| --- | --- | --- |
| `values` | all three | The `.dfx` file that belongs to a `.dfd` |
| `encoding` | all three | `auto` (default), or any character set name or MIBEnum number 4D knows, e.g. `"Shift_JIS"` or `17` |
| `date-order` | all three | `auto` (default), `dmy`, `mdy`, `ymd`, or `system` |
| `empty-position` | read, inspect | `carry` (default) or `clear` |
| `max-input-bytes` | read, inspect | Per-file limit; default 67108864 |
| `layout` | write | `fields` (default, `K0001/1 …`) or `lines` (compact value lines) |
| `overwrite` | write | Boolean; default False |

```4d
$qdas:=cs.QDAS.Transfer.new($target)
$result:=$qdas.read(File("/DATA/in.dfd"); New object("values"; File("/DATA/in.dfx")))
If ($result.ok)
  For each ($characteristic; $result.value.document.characteristics)
    // Attribute 0 = valid. 255/256 are placeholders, not measurements of 0.
    $valid:=$characteristic.measurements.query("K0002 = 0")
    $average:=$valid.average("K0001")
  End for each
End if
```

## Document

```json
{
  "header": {"K0100": "1"},
  "parts": [{"index": 1, "fields": {"K1001": "4711", "K1002": "Bearing"}}],
  "characteristics": [{
    "index": 1, "part": 1, "measurementCount": 2,
    "fields": {"K2001": "1", "K2002": "Diameter", "K2101": "20.05"},
    "measurements": [
      {"K0001": 20.01, "K0002": 0, "K0004": "12.03.2026/14:12:35", "K0006": "B1", "dateTime": "2026-03-12T14:12:35"},
      {"K0001": 0, "K0002": 255}
    ]
  }],
  "records": [{"key": "K5111/1", "value": "1"}]
}
```

* **K-keys are the property names.** Descriptive fields are Text exactly as in
  the file; use `Num($text; ".")` for limits and nominal values.
* Value fields are Numbers where the manual defines a number. `K0004` stays the
  Text in the file, and `dateTime` beside it is the interpreted value.
* `/0` fields are resolved into each part or characteristic.
* Attribute, error-type and error-log-sheet characteristics (`K2004` = 1, 5, 6)
  use `K0020` (subgroup size × 1000) and `K0021` (errors) instead of `K0001`.
* `records` holds lines that are carried, not interpreted: K3xxx, K4xxx
  catalogues, K5xxx structure and anything with an unusual index.

### Dates

The manual (3.1.3.2) allows `DD.MM.YYYY`, `MM/DD/YYYY` and `YYYY-MM-DD`, so the
separator states the order. Not every program respects that, hence `date-order`.

| `date-order` | Reading | Writing |
| --- | --- | --- |
| `auto` | The separator decides. Only where the manual defines nothing (`03-04-2026`) the regional order is used, with a `date_order_assumed` diagnostic | An existing `K0004` is written verbatim. `dateTime` alone is written in the regional order, with the separator the manual assigns to it |
| `dmy`, `mdy`, `ymd` | This order, whatever the separator | Every date is rewritten in this order |
| `system` | The regional order, whatever the separator | Every date is rewritten in the regional order |

* A four-digit first number is always the year.
* A date that is impossible in the chosen order gets no `dateTime` and a
  `date_unparsed` diagnostic. The order is never switched for single dates.
* The manual has no century rule. 69-99 mean 19xx and 00-68 mean 20xx.
* `dateTime` is `YYYY-MM-DDThh:mm:ss` without a time zone. A date without a time
  reads as `T00:00:00`.
* To add a measurement, set `dateTime` or `K0004`, not both. To change a date,
  remove the other one; `write` refuses a pair that disagrees.
* `system` makes the result depend on the computer. If a file needed an explicit
  order to be read, pass one to `write` too, so the output follows the manual.

```4d
$options:=New object("encoding"; "Shift_JIS"; "date-order"; "dmy"; "empty-position"; "clear")
$result:=$qdas.read($file; $options)
$row:=New object("K0001"; 20.03; "dateTime"; String(Current date; ISO date; Current time))
```

### Encoding

* `auto`: a byte order mark selects UTF-8 or UTF-16. Without one the file is read
  as windows-1252; if the bytes are also valid UTF-8, a `possible_utf8` diagnostic
  is returned. Writing gives plain ASCII when possible, otherwise UTF-8 with BOM.
* `windows-1252`, `utf-8`, `utf-16le` and `utf-16be` (or their MIBEnum) are handled
  by the executable, because Q-DAS requires a byte order mark for Unicode.
* Every other character set is converted with `Convert to text` and
  `CONVERT FROM TEXT`, through a private temporary folder. A byte order mark in
  the file still wins. Text that does not survive the conversion is refused.
* Character sets that change the bytes 0x0F and 0x14 (UTF-32, for example) are
  refused, because those bytes are the separators.
* With such a character set `max-input-bytes` counts the converted UTF-8 text.

### Empty positions

Compact lines carry date, batch, cavity, operator, machine and gage forward until
replaced; `0` or `#` cancels them (manual 3.1.1.5). The manual neither shows nor
explains an empty position (`¶¶`), so it is an option:

| `empty-position` | `2¶0¶¶0¶¶3` after `1¶0¶12.03.26¶0¶#B1¶2` |
| --- | --- |
| `carry` | Date and batch keep their previous values, like omitted trailing fields |
| `clear` | Date and batch have no value, on this line and later ones, until set again |

An `empty_position` diagnostic with the first line and the count appears whenever
the choice made a difference. Omitted trailing fields always carry over. `write`
never produces an empty position that depends on this option.

### Reading

* Carry-over applies to compact lines only.
* In K-field notation, additional data belongs to the value above it; `/0`
  belongs to every value of the current round.
* An omitted attribute becomes `K0002: 0`. An empty measured value is Null.
* Decimal comma and dot are both accepted.
* Several parts own the characteristics that follow them in the file.
* `diagnostics` lists what was tolerated: `possible_utf8`, `missing_field`,
  `short_value_line`, `part_assignment`, `date_unparsed`, `date_order_assumed`,
  `empty_position`.

### Writing

* `K0100` is always computed. `index` and `measurementCount` may be omitted.
  `part` defaults to 1. K1001, K1002, K2001 and K2002 are required.
* A Null measured value is written as value 0 with attribute 255.
* `lines` needs equally long series and only the ten compact fields. It refuses
  data it cannot express instead of dropping it.
* Control characters in any text are rejected, so data cannot inject lines.
* A finished file appears under its final name in one step. For a pair, the
  `.dfx` appears before the `.dfd`; the two are not one atomic operation.

## Failures

`{ok:False, failureKind, error:{code, message, …}}`, with `stdout`, `stderr` and
`exitCode` when a process ran.

| failureKind | Cause |
| --- | --- |
| `argument` | Wrong 4D argument or option; nothing was launched |
| `process` | Missing executable, launch failure, timeout, abnormal exit |
| `protocol` | The executable's reply was not valid protocol 1 |
| `conversion` | 4D could not convert the character set; `error.code` is `encoding` |
| `converter` | A regular CLI failure, below |

| Exit | `error.code` | Extra properties |
| --- | --- | --- |
| 2 | `invalid_arguments` | `argument` |
| 3 | `io`, `output_exists` | `source` |
| 4 | `malformed` | `source` (`input` or `values`), `line`, `key` |
| 4 | `invalid_document` | `path`, e.g. `characteristics[0].measurements[3].K0001` |
| 5 | `unsupported` | `line`, `key` or `path` |
| 6 | `resource_limit` | `source` |
| 7 | `encoding` | `source` or `line` |

Not supported: study keys (`K0001/1/0/part/trial/operator`), several `K0100` data
sets in one file, appending to a growing `.dfx`.

Calls are synchronous with a 30-second timeout. `write` passes the document
through a file in the temporary folder and deletes it afterwards.
Underscore members are internal by convention.
