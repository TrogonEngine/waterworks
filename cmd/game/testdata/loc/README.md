# Test-only catalogues

`ar.json` and `he.json` translate only the room 6 book (`book.*`) for the bidirectional shaping checks (§16.4, "test-only Arabic and CJK locales"). Every other key falls back to English. They are not shipping translations and have not been reviewed by native speakers. Development builds load one with `-test-locale=ar` or `-test-locale=he`; release builds do not embed them.

Each page mixes directions on purpose: the Latin pump letters, digits and final punctuation sit inside right-to-left sentences, and `book.1.2` and the Hebrew title carry harakat and niqqud.
