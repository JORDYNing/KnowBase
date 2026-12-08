package sandbox

import "testing"

func TestIsStandardTemplateRecognizesProviderScopedName(t *testing.T) {
	for _, name := range []string{"gamelib", "team/gamelib", "project-b89e/Gamelib"} {
		if !isStandardTemplate(name) {
			t.Fatalf("expected %q to identify the Gamelib standard template", name)
		}
	}
	if isStandardTemplate("gamelib-custom") {
		t.Fatal("custom template must not be treated as the standard template")
	}
	if isStandardTemplate(DesktopTemplateName) {
		t.Fatal("the desktop sibling must not be classified as the CLI standard template")
	}
}

func TestIsDesktopTemplateRecognizesProviderScopedName(t *testing.T) {
	for _, name := range []string{"gamelib-desktop", "team/gamelib-desktop", "project-b89e/Gamelib-Desktop"} {
		if !isDesktopTemplate(name) {
			t.Fatalf("expected %q to identify the Gamelib desktop template", name)
		}
	}
	if isDesktopTemplate("gamelib") {
		t.Fatal("the CLI template must not be classified as desktop")
	}
	if isDesktopTemplate("gamelib-desktop-custom") {
		t.Fatal("a similarly prefixed custom name must not be the desktop template")
	}
}

func TestClassifyGamelibTemplatePrefersNameOverImage(t *testing.T) {
	standard, desktop := classifyGamelibTemplate(DesktopTemplateName, DefaultDockerImage)
	if standard || !desktop {
		t.Fatalf(
			"named desktop template must be desktop even if the image repo matches CLI, got standard=%v desktop=%v",
			standard, desktop,
		)
	}
	standard, desktop = classifyGamelibTemplate(StandardTemplateName, DefaultDesktopDockerImage)
	if !standard || desktop {
		t.Fatalf(
			"named CLI template must stay CLI even if the image tag is desktop, got standard=%v desktop=%v",
			standard, desktop,
		)
	}
}

func TestClassifyGamelibTemplateNamelessImageUsesTag(t *testing.T) {
	standard, desktop := classifyGamelibTemplate("", DefaultDockerImage)
	if !standard || desktop {
		t.Fatalf("CLI image with no name must be standard, got standard=%v desktop=%v", standard, desktop)
	}
	standard, desktop = classifyGamelibTemplate("", DefaultDesktopDockerImage)
	if standard || !desktop {
		t.Fatalf("desktop image with no name must be desktop, got standard=%v desktop=%v", standard, desktop)
	}
	standard, desktop = classifyGamelibTemplate("", DefaultCubeDesktopTemplateImage)
	if standard || !desktop {
		t.Fatalf("Cube desktop image with no name must be desktop, got standard=%v desktop=%v", standard, desktop)
	}
}
