// The web app's own lint rules, as the plugin `finchie` (eslint.config.js).
import ts from "typescript";

/** @import { Rule } from "eslint" */
/** @typedef {Parameters<NonNullable<Rule.RuleListener["CallExpression"]>>[0]} CallExpression */

const conversions = new Set(["Number", "parseFloat", "parseInt"]);

/** @param {CallExpression["callee"]} callee */
function convertsWhat(callee) {
    if (callee.type === "Identifier" && conversions.has(callee.name)) return `${callee.name}()`;
    if (
        callee.type === "MemberExpression" && !callee.computed && callee.object.type === "Identifier" && callee.object.name === "Number"
        && callee.property.type === "Identifier" && (callee.property.name === "parseFloat" || callee.property.name === "parseInt")
    ) return `Number.${callee.property.name}()`;
    return undefined;
}

/**
 * A string, or what may be one: any and unknown, unions holding a string.
 * @param {ts.Type} type
 * @returns {boolean}
 */
function mayBeString(type) {
    if (type.isUnion() || type.isIntersection()) return type.types.some(mayBeString);
    return (type.flags & (ts.TypeFlags.StringLike | ts.TypeFlags.Any | ts.TypeFlags.Unknown)) !== 0;
}

/**
 * Amounts arrive as decimal strings and are reckoned with #lib/money.js (ADR 0004), so nothing turns a string
 * into a number but money.ts's approx() and numbers.ts's wholeNumber(). Told by the value's type, not its
 * name, so an amount is found however many variables it passed through.
 * @type {Rule.RuleModule}
 */
export const noNumberFromString = {
    meta: {
        type: "problem",
        docs: { description: "Disallow turning a string into a number outside #lib/money.js and #lib/numbers.js" },
        messages: {
            refused: "{{conversion}} turns a value of type {{type}} into a floating-point number. Amounts are decimal strings (ADR 0004), and floating point loses their cents: add, subtract, multiply, divide, round, and format them with #lib/money.js, and use its approx() only for a bar's width or a percentage. A whole number written in digits, such as an id, a page, or a month, is wholeNumber() from #lib/numbers.js.",
        },
        schema: [],
    },
    create(context) {
        const services = context.sourceCode.parserServices;
        if (!services?.program) return {};
        const checker = services.program.getTypeChecker();

        /**
         * @param {Rule.Node} node
         * @param {CallExpression["arguments"][number] | undefined} value
         * @param {string} conversion
         */
        function check(node, value, conversion) {
            if (!value || value.type === "SpreadElement") return;
            const type = services.getTypeAtLocation(value);
            if (mayBeString(type)) context.report({ node, messageId: "refused", data: { conversion, type: checker.typeToString(type) } });
        }

        return {
            CallExpression(node) {
                const conversion = convertsWhat(node.callee);
                if (conversion) check(node, node.arguments[0], conversion);
            },
            NewExpression(node) {
                const conversion = convertsWhat(node.callee);
                if (conversion) check(node, node.arguments[0], `new ${conversion}`);
            },
            UnaryExpression(node) {
                if (node.operator === "+" || node.operator === "-") check(node, node.argument, `Unary ${node.operator}`);
            },
        };
    },
};
