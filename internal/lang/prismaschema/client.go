package prismaschema

import (
	"fmt"
	"strings"
)

// The names that the written declarations give what every client has, for who reads the calls on them.
const (
	Client   = "PrismaClient"
	Delegate = "ModelDelegate" // the interface of the operations; each model's own (UserDelegate) extends it
	suffix   = "Delegate"
	row      = "Payload"
)

// scalars are the types of fields in TypeScript.
var scalars = map[string]string{"String": "string", "Boolean": "boolean", "Int": "number", "BigInt": "bigint", "Float": "number",
	"Decimal": "Prisma.Decimal", "DateTime": "Date", "Json": "Prisma.JsonValue", "Bytes": "Uint8Array"}

// argTypes are the types that the library writes for each model and that code names in annotations. What they hold is the fields' business, which
// the calls state themselves.
var argTypes = []string{"WhereInput", "WhereUniqueInput", "CreateInput", "UncheckedCreateInput", "CreateManyInput", "UpdateInput", "UncheckedUpdateInput",
	"UpdateManyMutationInput", "OrderByWithRelationInput", "OrderByWithRelationAndSearchRelevanceInput", "Select", "Include", "Omit", "DefaultArgs", "FindManyArgs", "FindFirstArgs", "FindUniqueArgs",
	"CreateArgs", "UpdateArgs", "UpsertArgs", "DeleteArgs", "ScalarFieldEnum", "ScalarWhereInput", "ScalarWhereWithAggregatesInput", "CreateNestedManyWithoutInput", "AggregateArgs", "GroupByArgs", "CountArgs"}

// (one signature for $transaction, whose other form takes a list: what its callback is given is so known without choosing between two)
const common = `export class PrismaClient<T = any, U = any, V = any> {
  constructor(options?: any);
  $connect(): Promise<void>;
  $disconnect(): Promise<void>;
  $on(event: any, callback: (event: any) => void): PrismaClient;
  $use(middleware: (params: any, next: (params: any) => Promise<any>) => Promise<any>): void;
  $extends(extension: any): PrismaClient;
  $transaction<R>(fn: (tx: PrismaClient) => Promise<R>, options?: any): Promise<R>;
  $queryRaw<R = any>(query: any, ...values: any[]): Promise<R>;
  $executeRaw(query: any, ...values: any[]): Promise<number>;
  $queryRawUnsafe<R = any>(query: string, ...values: any[]): Promise<R>;
  $executeRawUnsafe(query: string, ...values: any[]): Promise<number>;
%s}
export interface ModelDelegate<T> {
  findUnique(args: any): Promise<T | null>;
  findUniqueOrThrow(args: any): Promise<T>;
  findFirst(args?: any): Promise<T | null>;
  findFirstOrThrow(args?: any): Promise<T>;
  findMany(args?: any): Promise<T[]>;
  create(args: any): Promise<T>;
  createMany(args?: any): Promise<Prisma.BatchPayload>;
  createManyAndReturn(args?: any): Promise<T[]>;
  update(args: any): Promise<T>;
  updateMany(args: any): Promise<Prisma.BatchPayload>;
  updateManyAndReturn(args: any): Promise<T[]>;
  upsert(args: any): Promise<T>;
  delete(args: any): Promise<T>;
  deleteMany(args?: any): Promise<Prisma.BatchPayload>;
  count(args?: any): Promise<any>;
  aggregate(args: any): Promise<any>;
  groupBy(args: any): Promise<any[]>;
}
`

const namespace = `  export type TransactionClient = PrismaClient;
  export type DefaultPrismaClient = PrismaClient;
  export type PrismaClientOptions = any;
  export type Sql = any;
  export type Decimal = any;
  export const Decimal: any;
  export type JsonValue = any;
  export type JsonObject = any;
  export type JsonArray = any;
  export type InputJsonValue = any;
  export type InputJsonObject = any;
  export type InputJsonArray = any;
  export type NullableJsonNullValueInput = any;
  export type SortOrder = 'asc' | 'desc';
  export const SortOrder: { asc: 'asc', desc: 'desc' };
  export type QueryMode = 'default' | 'insensitive';
  export const QueryMode: { default: 'default', insensitive: 'insensitive' };
  export type TransactionIsolationLevel = string;
  export const TransactionIsolationLevel: { ReadUncommitted: 'ReadUncommitted', ReadCommitted: 'ReadCommitted', RepeatableRead: 'RepeatableRead', Serializable: 'Serializable' };
  export type Middleware = any;
  export type LogLevel = string;
  export type LogDefinition = any;
  export type QueryEvent = any;
  export type PrismaPromise<T> = Promise<T>;
  export type StringFilter = any;
  export type StringNullableFilter = any;
  export type DateTimeFilter = any;
  export type IntFilter = any;
  export interface BatchPayload { count: number }
  export const DbNull: any;
  export const JsonNull: any;
  export const AnyNull: any;
  export const ModelName: any;
  export const dmmf: any;
  export const empty: any;
  export function sql(strings: any, ...values: any[]): any;
  export function raw(text: string): any;
  export function join(values: any[], separator?: string): any;
  export function validator(...args: any[]): any;
  export function defineExtension(extension: any): any;
  export class PrismaClientKnownRequestError extends Error { code: string; meta?: any; clientVersion: string; constructor(message: string, options: any); }
  export class PrismaClientUnknownRequestError extends Error { clientVersion: string; constructor(message: string, options: any); }
  export class PrismaClientRustPanicError extends Error { clientVersion: string; }
  export class PrismaClientInitializationError extends Error { clientVersion: string; errorCode?: string; }
  export class PrismaClientValidationError extends Error { clientVersion: string; }
`

// DelegateOf is the name of the interface whose methods are the operations on model m.
func DelegateOf(m *Model) string { return m.Name + suffix }

// Of is the model whose delegate the type called name is (nil: none is).
func (s *Schema) Of(name string) *Model {
	if m, ok := strings.CutSuffix(name, suffix); ok {
		return s.byName[m]
	}
	return nil
}

// Operations are the methods of a model's delegate.
var Operations = []string{"findUnique", "findUniqueOrThrow", "findFirst", "findFirstOrThrow", "findMany", "create", "createMany", "createManyAndReturn", "update", "updateMany",
	"updateManyAndReturn", "upsert", "delete", "deleteMany", "count", "aggregate", "groupBy"}

// Called is the model whose delegate is the client's member called name (nil: none is).
func (s *Schema) Called(name string) *Model {
	for _, m := range s.Models {
		if member(m.Name) == name {
			return m
		}
	}
	return nil
}

// member is the client's member for a model: its name, the first letter small.
func member(model string) string { return strings.ToLower(model[:1]) + model[1:] }

// Declarations are the client's declarations, as far as the calls on it need them: the members of PrismaClient, a model's operations, and its
// records. `prisma generate` writes them where the program is built; no checkout has them.
func (s *Schema) Declarations() string {
	var members, out strings.Builder
	for _, m := range s.Models {
		fmt.Fprintf(&members, "  readonly %s: %s;\n", member(m.Name), DelegateOf(m))
	}
	fmt.Fprintf(&out, common, members.String())
	enums := map[string]bool{}
	for _, e := range s.Enums {
		enums[e.Name] = true
		var values, types []string
		for _, v := range e.Values {
			values, types = append(values, fmt.Sprintf("%s: '%s'", v, v)), append(types, "'"+v+"'")
		}
		if len(types) == 0 {
			types = []string{"never"}
		}
		fmt.Fprintf(&out, "export const %s: { %s };\nexport type %s = %s;\n", e.Name, strings.Join(values, ", "), e.Name, strings.Join(types, " | "))
	}
	typeOf := func(f *Field) string {
		t := scalars[f.Type]
		switch {
		case t != "":
		case enums[f.Type]:
			t = f.Type
		default:
			t = "any" // a composite type, Unsupported("…")
		}
		if f.List {
			t += "[]"
		}
		if f.Option {
			t += " | null"
		}
		return t
	}
	for _, m := range s.Models {
		fmt.Fprintf(&out, "export interface %s {\n", m.Name)
		for _, f := range m.Fields {
			if f.Relation == "" {
				fmt.Fprintf(&out, "  %s: %s;\n", f.Name, typeOf(f))
			}
		}
		fmt.Fprintf(&out, "}\nexport interface %s%s extends %s {\n", m.Name, row, m.Name) // with what include and select bring
		for _, f := range m.Fields {
			if f.Relation == "" {
				continue
			}
			t := f.Relation + row
			if f.List {
				t += "[]"
			} else if f.Option {
				t += " | null"
			}
			fmt.Fprintf(&out, "  %s: %s;\n", f.Name, t)
		}
		fmt.Fprintf(&out, "  _count: any;\n}\nexport interface %s extends ModelDelegate<%s%s> {}\n", DelegateOf(m), m.Name, row)
	}
	out.WriteString("export namespace Prisma {\n" + namespace)
	for _, m := range s.Models {
		for _, a := range argTypes {
			fmt.Fprintf(&out, "  export type %s%s = any;\n", m.Name, a)
		}
		fmt.Fprintf(&out, "  export type %sGetPayload<T = any> = %s%s;\n  export const %sScalarFieldEnum: any;\n", m.Name, m.Name, row, m.Name)
	}
	out.WriteString("}\nexport namespace $Enums {\n")
	for _, e := range s.Enums {
		fmt.Fprintf(&out, "  export type %s = any;\n  export const %s: any;\n", e.Name, e.Name)
	}
	out.WriteString("}\n")
	return out.String()
}
