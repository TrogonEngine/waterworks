// Package rooms holds the rooms of the reference game: one small
// third-person game (a few rooms, a walking character, switches and
// doors, a patrolling NPC, sound) that grows through every milestone
// (blueprint §13). A milestone is done when this game demonstrates it.
//
// The game and editor load authored scenes by GUID. The original M2
// agent batch is retained as a test fixture only.
//
// # Room 1: the entry hall
//
// The M2 exit gate "an agent builds the first reference-game room through
// cmd.batch and verifies it with a capture" builds this room
// (cmd/internal/integration, TestAgentReferenceRoom). Units are metres,
// Y is up, -Z is north (forward).
//
// An 8 m by 8 m hall, open to the south (+Z) where the camera stands,
// with walls 3 m high on the west, east and north sides and a doorway
// 2 m wide and 2.2 m high in the middle of the north wall, where a door
// will hang (M3). A crate stands west of the centre; the sun shines from
// the south-west, high, and casts shadows; a warm lamp burns by the west
// wall, in that wall's shadow. Every entity is a child of the root "room1".
//
//	entity                         UUID                                  centre (m)          size (m)
//	room1 (root)                   90680fe6-2123-4639-9ba0-644a5aa956c8  0, 0, 0             -
//	floor                          fd8c88a3-d83d-4bff-8f46-9f630e6fa726  0, -0.1, 0          8 x 0.2 x 8
//	wall west                      1eaba308-017d-4f38-b633-cf7853a564a6  -4.1, 1.5, 0        0.2 x 3 x 8
//	wall east                      77be9dc0-7dbd-499f-bc98-c0c39485e8e6  4.1, 1.5, 0         0.2 x 3 x 8
//	wall north, west of the door   3c434535-9fe1-4f88-94b3-3e90d51823a4  -2.6, 1.5, -4.1     3.2 x 3 x 0.2
//	wall north, east of the door   132ad4e5-62fa-463f-b5f1-f9b56f6b11e7  2.6, 1.5, -4.1      3.2 x 3 x 0.2
//	lintel over the door           37112afb-5512-4489-b032-2a761ec68eea  0, 2.6, -4.1        2 x 0.8 x 0.2
//	crate                          5838ad1b-cdf0-4caa-91e4-e8681c5fdde0  -1.5, 0.5, 0.5      1 x 1 x 1
//	lamp (point light)             31a844bb-29be-4ab0-af35-c0f8c6373365  -3, 1.2, 2.5        range 2.5
//	sun                            c3d6049b-1f72-45f4-ba13-87a6ff92fde4  -                   -
//
// The sun is white, of radiance 0.7, with ambient 0.25, shadows on and a
// shadow distance of 30 m. It shines along (1, -1.5, -0.5) normalized
// (its rotation turns local -Z to that direction), so the crate's shadow
// falls on the floor east of it, around (-0.7, 0, 0.2), and the west
// wall shades the floor out to x = -2. The lamp is a point light of
// colour (1, 0.35, 0.05) and intensity 1.5 in that shade, so the floor
// beneath it is a pool of orange light.
//
// Assets, all under assets/rooms/room1:
//
//	block.gltf       b467d44a-bddc-4b2c-a556-caecc73d616d  a unit cube centred on the origin; its mesh,
//	                                                       the sub-asset "mesh/0", has the GUID
//	                                                       f95db441-2f66-8943-8381-5895383ed36d
//	floor.material   96704976-334b-45d0-aecd-8f20e2d5cc18  light grey, rough
//	wall.material    dd2771df-356a-4913-bd4c-331b3937d106  grey-blue plaster
//	crate.material   462aa52a-6c33-466d-a9bd-7aef60deae5e  brown wood
//
// Every box is the block mesh scaled by its world.transform; the colours
// come from the materials (gfx.mesh_instance's colour is white).
package rooms

import _ "embed"

//go:embed waterworks.scene
var level string

// Level returns the canonical scene shared by the editor and the game.
func Level() []byte { return []byte(level) }
