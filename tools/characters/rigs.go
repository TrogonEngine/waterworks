package main

func (c *character) keeper() {
	root := c.joint("root", -1, vec{})
	hips := c.joint("hips", root, vec{0, .76, 0})
	waist := c.joint("waist", hips, vec{0, .91, 0})
	chest := c.joint("chest", waist, vec{0, 1.1, 0})
	neck := c.joint("neck", chest, vec{0, 1.335, 0})
	head := c.joint("head", neck, vec{0, 1.5, 0})
	back := c.joint("back", chest, vec{0, 1.07, .235})
	hat := c.joint("helmet", head, vec{0, 1.64, 0})
	lamp := c.joint("lamp", hat, vec{0, 1.675, -.221})
	c.part(hips, 0, vec{}, vec{.275, .24, .206})
	c.part(waist, 1, vec{}, vec{.27, .074, .21})
	c.part(waist, 2, vec{0, 0, -.211}, vec{.063, .049, .02})
	c.part(chest, 0, vec{}, vec{.282, .302, .209})
	c.part(neck, 4, vec{}, vec{.184, .105, .168})
	c.part(head, 1, vec{}, vec{.204, .221, .198})
	c.part(head, 4, vec{0, .015, -.121}, vec{.19, .115, .107})
	c.part(head, 3, vec{0, .018, -.141}, vec{.177, .095, .096})
	c.part(hat, 2, vec{}, vec{.236, .186, .227})
	c.part(hat, 2, vec{0, -.05, -.024}, vec{.278, .033, .263})
	c.part(lamp, 1, vec{}, vec{.075, .075, .042})
	c.part(lamp, 3, vec{0, 0, -.03}, vec{.052, .052, .027})
	c.part(back, 4, vec{}, vec{.2, .253, .094})
	c.part(back, 2, vec{0, .02, .074}, vec{.2, .035, .039})
	for side, sign := range []float32{-1, 1} {
		suffix := []string{"_l", "_r"}[side]
		joint := func(name string, parent int, x, y, z float32) int {
			return c.joint(name+suffix, parent, vec{x * sign, y, z})
		}
		thigh := joint("thigh", hips, .13, .74, 0)
		knee := joint("knee", thigh, .13, .405, -.025)
		ankle := joint("ankle", knee, .13, .12, 0)
		toe := joint("toe", ankle, .13, .08, -.112)
		collar := joint("collar", chest, .16, 1.25, 0)
		arm := joint("arm", collar, .30, 1.27, 0)
		elbow := joint("elbow", arm, .335, .99, .01)
		hand := joint("hand", elbow, .343, .755, -.05)
		c.part(thigh, 0, vec{0, -.148, 0}, vec{.122, .225, .128})
		c.part(knee, 1, vec{0, -.142, .02}, vec{.105, .225, .108})
		c.part(knee, 4, vec{0, 0, -.083}, vec{.104, .10, .052})
		c.part(knee, 2, vec{0, -.082, 0}, vec{.111, .032, .115})
		c.part(ankle, 1, vec{0, 0, -.047}, vec{.11, .119, .178})
		c.part(toe, 4, vec{}, vec{.111, .078, .124})
		c.part(collar, 4, vec{.08 * sign, .035, 0}, vec{.139, .104, .148})
		c.part(arm, 0, vec{.019 * sign, -.116, 0}, vec{.105, .196, .124})
		c.part(elbow, 0, vec{0, -.093, -.02}, vec{.098, .168, .099})
		c.part(elbow, 2, vec{0, -.166, -.034}, vec{.095, .035, .094})
		c.part(hand, 1, vec{}, vec{.08, .095, .083})
		for i, name := range []string{"thumb", "index", "middle", "ring", "little"} {
			x, z := .335, float32(i-2)*.031-.045
			if i == 0 {
				x = .286
			}
			base := joint(name, hand, float32(x), .725, z)
			tip := joint(name+"_tip", base, float32(x), .672, z-.005)
			c.part(base, 1, vec{0, -.018, 0}, vec{.026, .044, .019})
			c.part(tip, 1, vec{-.009 * sign, 0, 0}, vec{.023, .031, .019})
		}
	}
}

func (c *character) tender() {
	root := c.joint("root", -1, vec{})
	body := c.joint("chest", root, vec{0, .57, 0})
	head := c.joint("head", body, vec{0, .889, 0})
	eye := c.joint("lens", head, vec{0, .9, -.226})
	cap := c.joint("cap", head, vec{0, 1.03, 0})
	winder := c.joint("winder", body, vec{0, .65, .28})
	c.part(body, 4, vec{}, vec{.34, .33, .26})
	c.part(body, 2, vec{}, vec{.35, .055, .27})
	c.part(head, 0, vec{}, vec{.294, .224, .245})
	c.part(eye, 2, vec{}, vec{.142, .142, .052})
	c.part(eye, 3, vec{0, 0, -.034}, vec{.106, .106, .064})
	c.part(cap, 2, vec{}, vec{.253, .083, .211})
	c.part(winder, 2, vec{}, vec{.17, .054, .065})
	for side, s := range []float32{-1, 1} {
		joint := func(name string, parent int, x, y, z float32) int {
			return c.joint(name+[]string{"_l", "_r"}[side], parent, vec{x * s, y, z})
		}
		hip := joint("thigh", body, .189, .35, 0)
		knee := joint("knee", hip, .19, .21, -.04)
		foot := joint("ankle", knee, .19, .094, 0)
		arm := joint("arm", body, .34, .67, 0)
		elbow := joint("elbow", arm, .42, .511, 0)
		hand := joint("hand", elbow, .42, .40, -.16)
		c.part(hip, 2, vec{0, -.06, 0}, vec{.078, .131, .076})
		c.part(knee, 1, vec{}, vec{.091, .123, .091})
		c.part(foot, 4, vec{0, 0, -.034}, vec{.125, .094, .173})
		c.part(arm, 2, vec{.03 * s, -.063, 0}, vec{.071, .14, .086})
		c.part(elbow, 4, vec{0, -.056, -.069}, vec{.071, .104, .13})
		c.part(hand, 1, vec{}, vec{.09, .082, .06})
		for i, dir := range []float32{-1, 1} {
			claw := joint([]string{"inner", "outer"}[i], hand, .42+.054*dir, .375, -.213)
			c.part(claw, 2, vec{}, vec{.03, .05, .086})
		}
		ear := joint("receiver", head, .289, .89, 0)
		c.part(ear, 4, vec{}, vec{.046, .109, .105})
	}
}
