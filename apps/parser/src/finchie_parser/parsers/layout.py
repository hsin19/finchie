"""Reading a page by position: words into printed rows, and words under the column headings they line up
with. Banks align columns differently (right-aligned amounts, centred headings), so each parser says which
way its own do."""

from collections.abc import Callable, Iterable, Mapping
from decimal import Decimal

from finchie_parser.errors import LayoutError
from finchie_parser.pdf import Word
from finchie_parser.text import amount


def rows_of(words: Iterable[Word], tolerance: float = 2.0) -> list[list[Word]]:
    """Words grouped into printed rows, top to bottom, each left to right: words whose tops are within
    `tolerance` points of a row's first word belong to it."""
    rows: list[list[Word]] = []
    for word in sorted(words, key=lambda w: (w.top, w.x0)):
        if rows and abs(rows[-1][0].top - word.top) <= tolerance:
            rows[-1].append(word)
        else:
            rows.append([word])
    return [sorted(row, key=lambda w: w.x0) for row in rows]


def nearest_column(word: Word, headings: Mapping[str, Word]) -> str:
    """The heading whose right edge is nearest the word's: amounts are printed right-aligned."""
    return min(headings, key=lambda name: abs(headings[name].x1 - word.x1))


def nearest_centre(word: Word, headings: Mapping[str, Word]) -> str:
    """The heading whose centre is nearest the word's: for headings centred over their columns."""
    return min(headings, key=lambda name: abs((headings[name].x0 + headings[name].x1) - (word.x0 + word.x1)))


def amounts_by_column(
    words: Iterable[Word],
    column_of: Callable[[Word], str | None],
    where: str,
    value: Callable[[str], Decimal] = amount,
) -> tuple[dict[str, Decimal], list[Word]]:
    """A row's amounts by the column `column_of` says each is under (None for any other word), and the other
    words. Two amounts under one column mean the columns were read wrong."""
    found: dict[str, Decimal] = {}
    rest: list[Word] = []
    for word in words:
        column = column_of(word)
        if column is None:
            rest.append(word)
            continue
        if column in found:
            raise LayoutError(f"{where}: two amounts under {column}")
        found[column] = value(word.text)
    return found, rest
