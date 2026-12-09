package golexicalhttp

import (
	"fmt"
	"slices"
)

const (
	compileRole = "compile"
	testRole    = "test"
	staticAxis  = "static_source"
)

func (c *composer) addRoute(route Route) (overlayRoute, error) {
	constructorPkg, err := c.base.packageFor(route.ConstructorDefinition, compileRole)
	if err != nil {
		return overlayRoute{}, err
	}
	handlerPkg, err := c.base.packageFor(route.HandlerDefinition, compileRole)
	if err != nil {
		return overlayRoute{}, err
	}
	if err := c.requireSourcePackage(route.Registration, compileRole, constructorPkg); err != nil {
		return overlayRoute{}, err
	}
	if err := c.requireSourcePackage(route.Branch, compileRole, handlerPkg); err != nil {
		return overlayRoute{}, err
	}
	anchor, err := c.createRouteNodes(route, constructorPkg, handlerPkg)
	if err != nil {
		return overlayRoute{}, err
	}
	if _, err := c.overlay.edge(anchor.PackageNodeID, anchor.APINodeID, "exposes",
		staticAxis, compileRole, "literal-serve-mux-registration", route.Registration, route.Branch); err != nil {
		return overlayRoute{}, err
	}
	if _, err := c.overlay.edge(anchor.HandlerNodeID, anchor.APINodeID, "implements",
		staticAxis, compileRole, "lexical-method-case", route.HandlerDefinition, route.Branch); err != nil {
		return overlayRoute{}, err
	}
	for _, call := range route.Calls {
		if err := c.addCall(anchor, handlerPkg, call); err != nil {
			return overlayRoute{}, err
		}
	}
	return anchor, nil
}

func (c *composer) createRouteNodes(route Route, ctorPkg, handlerPkg baseAnchor) (overlayRoute, error) {
	ctor, err := c.addDeclaration(route.Constructor, ctorPkg, route.ConstructorDefinition)
	if err != nil {
		return overlayRoute{}, err
	}
	handler, err := c.addDeclaration(route.Handler, handlerPkg, route.HandlerDefinition)
	if err != nil {
		return overlayRoute{}, err
	}
	components := append(slices.Clone(ctorPkg.components), route.Constructor.Name, route.Method, route.MuxPattern)
	api, err := c.overlay.node("api", "go-serve-mux-lexical-operation-v1",
		components, route.Registration, route.Branch)
	if err != nil {
		return overlayRoute{}, err
	}
	return overlayRoute{
		Selection: Query{ConstructorPackage: route.Constructor.PackagePath,
			ConstructorName: route.Constructor.Name, MuxPattern: route.MuxPattern, Method: route.Method},
		APINodeID: api, PackageNodeID: ctorPkg.id, ConstructorNodeID: ctor, HandlerNodeID: handler,
	}, nil
}

func (c *composer) addCall(anchor overlayRoute, handlerPkg baseAnchor, call CallRef) error {
	if err := c.requireSourcePackage(call.Use, compileRole, handlerPkg); err != nil {
		return err
	}
	definitionPkg, err := c.base.packageFor(call.Definition, compileRole)
	if err != nil {
		return err
	}
	target, err := c.addDeclaration(call.Declaration, definitionPkg, call.Definition)
	if err != nil {
		return err
	}
	_, err = c.overlay.edge(anchor.HandlerNodeID, target, "calls", staticAxis, compileRole,
		"go-lexical-call:"+anchor.APINodeID, call.Use, call.Definition)
	return err
}

func (c *composer) addTest(test TestLink) (OverlayTestReference, error) {
	selection := Query{ConstructorPackage: test.Constructor.PackagePath, ConstructorName: test.Constructor.Name,
		MuxPattern: test.MuxPattern, Method: test.Method}
	anchor, known := c.routes[selection]
	if !known {
		return OverlayTestReference{}, fmt.Errorf("test references unknown composed API route")
	}
	pkg, err := c.base.packageFor(test.TestDefinition, testRole)
	if err != nil {
		return OverlayTestReference{}, err
	}
	for _, file := range []Evidence{test.Request, test.TestServer, test.RequestHelper} {
		if err := c.requireSourcePackage(file, testRole, pkg); err != nil {
			return OverlayTestReference{}, err
		}
	}
	set, err := c.base.testSourceFor(test.TestDefinition)
	if err != nil {
		return OverlayTestReference{}, err
	}
	requestSet, err := c.base.testSourceFor(test.Request)
	if err != nil || requestSet.id != set.id {
		return OverlayTestReference{}, fmt.Errorf("test and request belong to different source sets")
	}
	testID, err := c.addDeclaration(test.Test, pkg, test.TestDefinition)
	if err != nil {
		return OverlayTestReference{}, err
	}
	link, err := c.overlay.edge(testID, anchor.APINodeID, "depends_on", staticAxis, testRole,
		"lexical-httptest-request-reference", test.Request, test.RequestHelper, test.TestServer)
	if err != nil {
		return OverlayTestReference{}, err
	}
	return OverlayTestReference{APINodeID: anchor.APINodeID, TestNodeID: testID,
		TestSourceNodeID: set.id, ReferenceEdgeID: link, Source: test.Request,
		RequestTargetShape: test.RequestTargetShape, RequestTargetLiteral: test.RequestTargetLiteral,
		TestDefinition: test.TestDefinition, TestServer: test.TestServer, RequestHelper: test.RequestHelper,
	}, nil
}

func (c *composer) requireSourcePackage(proof Evidence, role string, expected baseAnchor) error {
	actual, err := c.base.packageFor(proof, role)
	if err != nil {
		return err
	}
	if actual.id != expected.id {
		return fmt.Errorf("source range has the wrong base package anchor")
	}
	return nil
}

func (c *composer) addDeclaration(symbol Symbol, pkg baseAnchor, evidence Evidence) (string, error) {
	components := slices.Clone(pkg.components)
	kind, profile := "symbol", ""
	switch symbol.Kind {
	case "function":
		profile, components = "go-package-function-lexical-v1", append(components, symbol.Name)
	case "interface_method":
		profile = "go-interface-method-declaration-lexical-v1"
		components = append(components, symbol.Receiver, symbol.Name)
	case "test_function":
		kind, profile = "test", "go-test-function-lexical-v1"
		components = append(components, symbol.Name)
	default:
		return "", fmt.Errorf("unsupported lexical declaration kind")
	}
	id, err := c.overlay.node(kind, profile, components, evidence)
	if err != nil {
		return "", err
	}
	_, err = c.overlay.edge(c.base.moduleID, id, "contains", "structural", "",
		"lexical-declaration-in-module", evidence)
	return id, err
}
