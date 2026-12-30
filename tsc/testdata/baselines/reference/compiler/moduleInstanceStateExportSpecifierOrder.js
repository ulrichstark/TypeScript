//// [tests/cases/compiler/moduleInstanceStateExportSpecifierOrder.ts] ////

//// [moduleInstanceStateExportSpecifierOrder.ts]
// https://github.com/microsoft/TypeScript/issues/66115
// Whether a namespace is instantiated must not depend on the order of its export specifiers.

declare namespace TypesFirst {
    namespace Inner { interface Options {} export { Types, Options }; }
    namespace Types { interface Result {} }
}
declare namespace OptionsFirst {
    namespace Inner { interface Options {} export { Options, Types }; }
    namespace Types { interface Result {} }
}

const typesFirst = TypesFirst;
const optionsFirst = OptionsFirst;


//// [moduleInstanceStateExportSpecifierOrder.js]
"use strict";
// https://github.com/microsoft/TypeScript/issues/66115
// Whether a namespace is instantiated must not depend on the order of its export specifiers.
const typesFirst = TypesFirst;
const optionsFirst = OptionsFirst;
