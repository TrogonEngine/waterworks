# How each room shows its state without colour

Every state the player has to read has a cue in shape, movement or words, and every sound that carries information has a caption. Captions follow the *Sound captions* setting and work with the sound off. This table lists the cues in the code. Nobody with a colour vision deficiency or hearing loss has played the game yet.

| Room | State | Seen without colour | Caption |
| --- | --- | --- | --- |
| 1 Entry hall | Breaker on | Lever turned down, objective text changes | Breaker clicks on |
| | Plate pressed, door open | Plate sinks, door leaf slides away | Plate pressed, Plate released |
| 2 Sluice stairs | Fuse in reach, in hand, dropped | Prompt text, fuse in the Keeper's hand or on the floor | Fuse picked up, Fuse dropped |
| 3 Pump hall | Pumps running | Rotors turn, doors open, objective text | Fuse inserted · Pumps start |
| | Valves right, wrong | Gauge needles rise or swing back, wheel turned | Valve clicks into place, Valves reset |
| | North gate open | Gate leaf moved | North gate unlocks |
| 4 Switch gallery | Each dial | Pointer angle | Switch clicks |
| | Each board's level | Number of lit columns, height of the slate bar, one emblem shape per wall | Relays clicking, A switchboard lights fully |
| | Corridor open | Door leaf moved | Map corridor unlocks |
| 5 Sample store | Airlock | Seal leaves move | Airlock seal opens, shuts |
| | The right bottle | Aisle and shelf numbers, four corner brackets around it | Sample picked up, Bottle put back |
| | Analyser's answer | Objective text | Sample analysed, Analyser rejects the bottle |
| 6 Map room | Valve order | Diamond, circle and square with one, two and three marks; letters in the book | None: the room has no informational sound |
| 7 Depot | Main switch | Lever angle | Main switch thrown |
| | Each tender asleep or awake | Flag flat or upright, posture | Every tender is awake |
| | Crank | In the foreman's hand, then in the Keeper's | Crank handed over |
| 8 Yard | Wheel | Spokes and a marker bar turn | Water rushes into the basin |
| | Water | Level on the basin wall, spray while it rises | Water stops rising |

Tests that hold these cues:

- `TestGalleryCuesWithoutColour` and `TestGoldenStoreFocus` check shapes and brightness in the pictures of rooms 4 and 5.
- `TestSoundCaptions` plays five routes. Each informational sound has a caption on the same tick, each caption has its sound, and every caption above appears at least once except *Fuse dropped*.
- `TestCaptionsAreHUDTexts` checks that the HUD knows each caption, and the `assets/loc` tests that both languages have it.
- `TestGoldenPlaythroughFlashes` and `TestGoldenGalleryFlashes` count flashes: at most one in any second.
