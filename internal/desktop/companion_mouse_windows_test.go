//go:build windows

package desktop

import "testing"

// TestPrimaryMouseKeyIsALeftOrRightButton 主键只能是左键或右键，取不到系统设置时按左键算。
func TestPrimaryMouseKeyIsALeftOrRightButton(t *testing.T) {
	if k := primaryMouseKey(); k != vkLButton && k != vkRButton {
		t.Fatalf("unexpected key %#x", k)
	}
}

// TestShapeParentRoundTrip 父窗口尺寸写进去再读出来要一致。
func TestShapeParentRoundTrip(t *testing.T) {
	setShapeParent(268, 280)
	if w, h := shapeParent(); w != 268 || h != 280 {
		t.Fatalf("got %dx%d", w, h)
	}
}
