# ADR-429: Plural rules and number formats of CLDR 48

- **Date:** 2026-12-25
- **Status:** Accepted, approved by the owner. Amends ADR-266.

## Decision

- **Plural rules are Tela's own**, generated from CLDR 48 into Go conditions, with the compact exponent `c`/`e`; `x/text` keeps only language tags and matching. A compact pattern's form is of the number before the exponent, a currency's name and a unit's of the whole number.
- **Compact percentages** (and per mille) use the unit's short pattern from `units.json`, as ICU.
- **Every currency** a country uses or used has its symbol and name.
- **More skeleton stems:** increments, cash digits, integer width, per mille, exponent options, as ICU writes them; a percent or per mille still rounds to no fraction digits without a precision, as Intl's percent.
- **No measure units** in `i18n`. A package of their own, which only its importers pay, may come later.

## Why

CLDR 32 lacked `many` for millions in five languages. Ended currencies cost 4 KB to a program that formats amounts and 82 KB to one with names or messages. Unit names cannot be dropped by the linker from a program that reads skeletons from catalogs: Intl's 45 units, three widths, 107 KB compressed for the 113 locales; all of CLDR's, 500 KB.
