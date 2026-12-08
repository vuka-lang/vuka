# Errors

Every diagnostic the vuka toolchain reports has a stable code: the
compiler, `vuka vet`, the editor and the libraries' checks at boot. `E` is
an error and `W` a warning; the first two digits name the area. Each page
says what is wrong, why, and shows the fix. `vuka explain E0201` prints the
same page in the terminal.

## The compiler

| Code | |
|---|---|
| [E0001](./E0001) | Internal compiler error |
| [E0002](./E0002) | Type error |
| [E0003](./E0003) | Syntax error |
| [E0004](./E0004) | The Vuka runtime is too old |
| [E0005](./E0005) | A dependency doesn't compile |
| [E0006](./E0006) | A .templ file doesn't compile |

## Syntax, JSX and the language

| Code | |
|---|---|
| [E0100](./E0100) | Go statements in a markup func's body |
| [E0101](./E0101) | JSX syntax error |
| [E0102](./E0102) | JSX needs a target |
| [E0103](./E0103) | Two JSX targets |
| [E0104](./E0104) | The JSX target can't be used |
| [E0105](./E0105) | Can't lower a JSX element |
| [E0106](./E0106) | A component's attributes don't fit |
| [E0107](./E0107) | An event handler doesn't fit |
| [E0108](./E0108) | No such ref or attribute value |
| [E0109](./E0109) | A field reference names no field |
| [E0110](./E0110) | Misplaced ? |
| [E0111](./E0111) | Malformed match |
| [E0112](./E0112) | A pattern doesn't fit its subject |
| [E0113](./E0113) | match isn't exhaustive |
| [E0114](./E0114) | Unreachable case |
| [E0115](./E0115) | Malformed enum |
| [E0116](./E0116) | Malformed static |
| [E0117](./E0117) | Can't infer a static's type |
| [E0118](./E0118) | Static initialization cycle |
| [E0119](./E0119) | A static or field can't be used this way |
| [E0120](./E0120) | Conflicting overloads |
| [E0121](./E0121) | Ambiguous or unresolvable overload |
| [E0122](./E0122) | Can't infer a type argument |
| [E0123](./E0123) | A Class tagged vuka:"class" that no class attribute uses |
| [E0124](./E0124) | Code that can't run in the browser |
| [E0125](./E0125) | ui.State used with the wrong type |
| [E0126](./E0126) | Bad vuka.File |
| [E0127](./E0127) | ui.HTML isn't given one value per label |
| [E0128](./E0128) | A value doesn't fit its hole |
| [E0129](./E0129) | Attributes and a hand-written schema method |
| [E0130](./E0130) | A hook attribute that is no hook |
| [E0131](./E0131) | A function an around decorator can't wrap |
| [E0132](./E0132) | A value isn't written as its label |
| [E0133](./E0133) | An innerHTML value that is not a ui.RawHTML |
| [E0134](./E0134) | An innerHTML where it cannot be the content |
| [E0135](./E0135) | A ?= attribute that can't be left out by its value |
| [E0136](./E0136) | A prop's default that can't be |
| [E0137](./E0137) | A forward marker that marks no one element |
| [E0138](./E0138) | A tag passes an attribute on and the component has no forward element |
| [E0139](./E0139) | An attribute the component's forward element can't take |
| [E0141](./E0141) | A template has two scripts or two scoped stylesheets |
| [E0142](./E0142) | A template file has no package clause, or another package's |
| [E0143](./E0143) | An unknown element or template |
| [E0144](./E0144) | A tag leaves out a parameter |
| [E0146](./E0146) | A template file's Go declares no struct |
| [E0147](./E0147) | A template file declares several structs, and none is named after it |
| [E0148](./E0148) | A template file has Go and no markup |
| [E0149](./E0149) | A state written where nothing sends it to the page |
| [E0150](./E0150) | A write the browser can't run |
| [E0151](./E0151) | Markup outside a .vuka.html file |
| [E0152](./E0152) | A template file declares no struct above its markup |
| [E0153](./E0153) | A second template in a template file |
| [E0154](./E0154) | An island page that breaks its rules |
| [E0155](./E0155) | Tracked state used in a .go file |
| [E0156](./E0156) | A Go script with no end tag |
| [E0157](./E0157) | A Go script that is not the file's first element |
| [E0158](./E0158) | A tag leaves out a required field |
| [E0159](./E0159) | A model or for attribute names a field the form lacks |
| [E0160](./E0160) | A call in markup returns values markup can't take |
| [E0161](./E0161) | ui.FormOf names a field the model lacks |
| [E0162](./E0162) | A call in markup is short of an argument |
| [E0163](./E0163) | A statement's name used outside its scope |
| [E0164](./E0164) | A variant method missing variants |
| [E0165](./E0165) | Variant methods that disagree |
| [E0166](./E0166) | A pointer receiver on a value enum's variant |
| [E0167](./E0167) | A variant method every value enum generates |
| [E0168](./E0168) | A Push or Options step that cannot call its handler |
| [E0169](./E0169) | A struct needing a live connection without ui.Live |
| [E0170](./E0170) | An element read outside a method call |
| [E0171](./E0171) | An asChild tag whose children aren't one element |
| [E0172](./E0172) | An event calling a method the shape lacks |
| [E0173](./E0173) | A modifier an attribute cannot take |
| [E0174](./E0174) | A struct declared in a template and in its script file |
| [E0175](./E0175) | An enum variant with two causes |
| [E0176](./E0176) | A ui.Derived declared wrong |
| [E0177](./E0177) | A write to a ui.Derived |
| [E0178](./E0178) | A @ui.Notify that can't call its handler |
| [E0179](./E0179) | A @ui.Keep or @ui.Shared the browser can't keep |
| [E0180](./E0180) | A show or transition attribute that doesn't fit |
| [E0181](./E0181) | A generic component's type arguments can't be inferred |
| [E0182](./E0182) | A FormFor saved whose type is not a model |
| [E0183](./E0183) | A field setting given by its tag and by an attribute |
| [E0184](./E0184) | A form type method of the wrong shape |
| [E0185](./E0185) | A form type and its T sharing a field or a method |
| [E0186](./E0186) | A plain form tag's for= that names no form or field |
| [E0187](./E0187) | model on a hidden input (retired error) |
| [E0188](./E0188) | form= on a control naming a value that isn't a form |
| [E0189](./E0189) | A ui.Spec the compiler can tell is wrong |
| [E0190](./E0190) | A ui.Meta that describes no field |
| [E0191](./E0191) | A Call of a component that cannot be sent |
| [E0192](./E0192) | A func prop given a call that runs while the page renders |
| [E0193](./E0193) | A value an ActionOf[T] prop can't hold |
| [E0194](./E0194) | An action called outside an event, or with a value it does not take |
| [E0195](./E0195) | A widget whose Value or Choices don't fit its field |
| [E0196](./E0196) | A quoted value that is none of its prop type's constants |
| [E0197](./E0197) | Markup in a func literal that is Go |
| [E0198](./E0198) | A markup func's parameters don't fit |
| [E0199](./E0199) | An event calling a markup func |
| [W0101](./W0101) | A bare name is a field and a name of the package |
| [W0102](./W0102) | A live list's items have no key |
| [W0103](./W0103) | A live component in a loop has no key |
| [W0105](./W0105) | A hand-written use of uigen |
| [W0106](./W0106) | A hand-written ui.HTML or ui.IslandPage |
| [W0107](./W0107) | A .vuka.html file in the Go-header form |
| [W0108](./W0108) | A markup call fits both with and without the render's ctx |
| [W0109](./W0109) | More than one ? in one expression |
| [W0110](./W0110) | A ? on the right of && or || |
| [W0111](./W0111) | A bare ? on a call into another package |
| [W0112](./W0112) | An on… handler in templ.Attributes binds no event |
| [W0113](./W0113) | A pushed method assigning the fields of a page that is not live |
| [W0114](./W0114) | A read naming a method that writes |
| [W0115](./W0115) | model on a hidden input |
| [W0116](./W0116) | A step after a Push that runs before its reply |
| [W0117](./W0117) | A ui.Derived field: derived values are expressions |

## Decorators and attributes

| Code | |
|---|---|
| [E0201](./E0201) | Malformed attribute |
| [E0202](./E0202) | Attribute in the wrong place |
| [E0203](./E0203) | An attribute must start its own line |
| [E0204](./E0204) | Attribute without a declaration |
| [E0205](./E0205) | Bad parameter attribute |
| [E0206](./E0206) | Bad field attribute |
| [E0207](./E0207) | Attribute on the wrong kind of declaration |
| [E0208](./E0208) | Malformed decorator declaration |
| [E0209](./E0209) | A decorator composes itself |
| [E0210](./E0210) | A typed decorator in a composition |
| [E0211](./E0211) | Type decorator on a generic type |
| [E0212](./E0212) | Decorated init |
| [E0213](./E0213) | A declarer can't take this declaration |
| [E0214](./E0214) | Bad @export |
| [E0215](./E0215) | An attribute of a package the file doesn't import |

## Islands and live pages

| Code | |
|---|---|
| [E0301](./E0301) | Malformed island import |
| [E0302](./E0302) | Island imported twice |
| [E0303](./E0303) | Can't read an island component |
| [E0304](./E0304) | Can't read an island's props |
| [E0305](./E0305) | The JSX target can't import islands |
| [E0306](./E0306) | Malformed <ui.Island> |
| [E0307](./E0307) | Not an island component |
| [E0308](./E0308) | Bad hydration directive |
| [E0309](./E0309) | An island's attributes don't fit |
| [E0310](./E0310) | Island component not found |
| [E0311](./E0311) | Island component is ambiguous |
| [E0312](./E0312) | Two islands share a name |
| [E0313](./E0313) | A ui.Live{…} setting that is not Key |
| [E0314](./E0314) | A Key that is not string literals and fields |
| [E0315](./E0315) | Settings on an embed other than ui.Live |
| [E0316](./E0316) | A broadcast key declared twice |
| [E0317](./E0317) | A template construct a host build cannot compile |
| [E0318](./E0318) | A template expression a host build cannot compile |
| [E0319](./E0319) | A host layout without one {children} outside if and for |
| [E0320](./E0320) | Bad @ui.Island arguments |
| [E0321](./E0321) | Bad ui.Layout |
| [E0322](./E0322) | Bad bind: tag |
| [E0323](./E0323) | Bad defer: tag |
| [E0324](./E0324) | A deferred field has no loader |
| [E0325](./E0325) | Loading names a group the component doesn't defer |
| [E0326](./E0326) | Two handles share a name |
| [E0328](./E0328) | Bad validate: tag |
| [E0329](./E0329) | Bad ui.Live embedding |
| [E0330](./E0330) | An island page under @web.Live isn't live |
| [E0331](./E0331) | A page backed by a component isn't a GET |
| [E0332](./E0332) | @web.Get on a type without @ui.Island |
| [E0334](./E0334) | Two Update methods take URL parameters |
| [E0335](./E0335) | A LiveSchema field that isn't the page's |
| [E0336](./E0336) | A live page hook that doesn't fit |
| [E0337](./E0337) | A hook found by its name |
| [E0338](./E0338) | A hook declared by the constructor |
| [E0340](./E0340) | A path parameter the page doesn't have |
| [E0341](./E0341) | A timing attribute off a page's or component's method |
| [E0342](./E0342) | A deferred method no markup calls |
| [E0343](./E0343) | A deferred method called from Go |
| [E0344](./E0344) | A deferred method's result passed to a component |
| [E0345](./E0345) | Two timing attributes on one method |
| [E0346](./E0346) | A deferred method on a live page |
| [E0347](./E0347) | A deferred method of the wrong shape |
| [E0348](./E0348) | A fallback that stands in for no part |
| [E0349](./E0349) | A part naming another type's method |
| [E0350](./E0350) | A deferred call in no element |
| [E0351](./E0351) | A boundary's markup is misplaced |
| [E0352](./E0352) | A Suspense wait list names an unavailable binding |
| [E0353](./E0353) | A stream's loop isn't its container's only content |
| [E0354](./E0354) | A stream's Rows read outside its loop |
| [E0355](./E0355) | A stream row isn't one keyed element |
| [E0356](./E0356) | A stream's Delete given another type than its key |
| [E0357](./E0357) | An exported or bound stream |
| [E0358](./E0358) | A handler in a stream row isn't a push of a method |
| [E0359](./E0359) | A live component in a stream row |
| [E0360](./E0360) | A viewport event on an element that isn't a stream's container |
| [E0361](./E0361) | A viewport handler that doesn't take the edge row's key |
| [E0362](./E0362) | A form in a stream row that doesn't submit to a method taking it |
| [E0363](./E0363) | A form in a stream row that checks as the visitor types |
| [E0364](./E0364) | A Suspense timing that isn't a duration |
| [E0365](./E0365) | A component tag naming no component of the host build |
| [E0366](./E0366) | A component tag's arguments don't fit the component |
| [E0367](./E0367) | Content for a component without {children} |
| [E0368](./E0368) | Components that render each other without end |
| [E0369](./E0369) | Two template components with one name |
| [E0370](./E0370) | A deferred group's section is misplaced |
| [E0371](./E0371) | A variant or its value is unknown |
| [E0372](./E0372) | A client component reads what only the server has |
| [E0373](./E0373) | Markup a client component can't render yet |
| [E0374](./E0374) | Markup the HTML parser would rewrite in a client component |
| [E0375](./E0375) | A helper's body that doesn't derive a twin |
| [E0376](./E0376) | A JS command chain step a host build can't compile |
| [E0377](./E0377) | A signal read where the server renders |
| [E0378](./E0378) | A write in an on… attribute the browser can't run |
| [E0379](./E0379) | A template variable read by a member it does not give |
| [E0380](./E0380) | A host page reads a name that is no field and no template variable |
| [E0381](./E0381) | Two island files with one name |
| [E0382](./E0382) | A ui kit prop given a value it does not take |
| [E0383](./E0383) | A ui kit prop a host page cannot set that way |
| [E0384](./E0384) | An operator a host template's expressions don't have |
| [E0385](./E0385) | Markup written as is from what isn't a field of kind html |
| [E0386](./E0386) | A read of the element a host build can't compile |
| [E0387](./E0387) | A bind:value a host build can't compile |
| [E0388](./E0388) | An island placement the host build can't place |
| [E0389](./E0389) | An island prop its component doesn't take |
| [E0390](./E0390) | A server function a form can't call |
| [E0391](./E0391) | A server function called while the markup renders |
| [E0392](./E0392) | An optimistic effect that can't be sound |
| [E0393](./E0393) | A <ui.…> tag naming nothing of the ui kit |
| [E0394](./E0394) | A name declared as ctx in a host build |
| [E0395](./E0395) | An embed page's script with a package clause |
| [E0396](./E0396) | A declaration in an embed page's script |
| [E0397](./E0397) | A dot or blank import in an embed page's script |
| [E0398](./E0398) | A Go error in a call of an imported package |
| [E0399](./E0399) | An argument or result of a call that isn't data |
| [W0301](./W0301) | A live page routed as one that isn't live |
| [W0302](./W0302) | A live page configured by struct tags |
| [W0306](./W0306) | A hand-written LiveSchema |
| [W0307](./W0307) | Two components keeping one URL parameter |
| [W0308](./W0308) | A script names a ref, state or event its shape lacks |
| [W0309](./W0309) | A form method names no field of the form |
| [W0310](./W0310) | A form field has a placeholder and no label |
| [W0311](./W0311) | A form embeds a database model |
| [W0312](./W0312) | A form field's control leaves out a constraint attribute |
| [W0313](./W0313) | A depends tag names a field the form lacks |
| [W0314](./W0314) | A form field set by a single attribute |
| [W0315](./W0315) | A Key naming a field the URL sets |
| [W0320](./W0320) | A form component named by its former name in ui |
| [W0351](./W0351) | A Suspense wait list names a binding it never shows |
| [W0352](./W0352) | A Suspense on a live page waits for nothing |
| [W0353](./W0353) | A loader sets a field that isn't deferred to its group |

## Routes and the web app

| Code | |
|---|---|
| [E0400](./E0400) | A package called in markup without an import |
| [E0401](./E0401) | A route is declared twice |
| [E0402](./E0402) | A frontend serves a route a handler serves |
| [E0403](./E0403) | A handler isn't a function |
| [E0404](./E0404) | A route's attribute needs what the app doesn't have |
| [E0405](./E0405) | A handler parameter can't be bound |
| [E0406](./E0406) | A handler returns what the app can't write |
| [E0407](./E0407) | No provider for a dependency |
| [E0408](./E0408) | A type is provided twice |
| [E0409](./E0409) | A dependency cycle |
| [E0410](./E0410) | A constructor has the wrong shape |
| [E0411](./E0411) | A cron is wrong |
| [E0412](./E0412) | A cron is declared twice |
| [E0413](./E0413) | Bad TrustedProxies entry |
| [E0414](./E0414) | Implementation[T] finds no one type |
| [E0415](./E0415) | An environment variable is missing or invalid |
| [E0416](./E0416) | A .env file doesn't parse |
| [E0417](./E0417) | A view doesn't fit its template |
| [E0418](./E0418) | A service or controller that isn't a struct |
| [E0419](./E0419) | A dependency field the URL binds too |
| [E0420](./E0420) | A removed way to declare a dependency |
| [E0421](./E0421) | Two context processors give one variable |
| [E0422](./E0422) | A variable not every main gives |
| [E0423](./E0423) | A context processor variable read without a context |
| [E0424](./E0424) | An undefined name near a context processor variable |
| [E0425](./E0425) | A list entry that is no context processor |
| [E0426](./E0426) | Personal values sent to the browser |
| [E0427](./E0427) | A web.Var read the app doesn't give |
| [E0428](./E0428) | Context processors that need each other |
| [E0429](./E0429) | A web.Asset path that names no static file |
| [E0430](./E0430) | A CORS declaration that cannot work |
| [E0431](./E0431) | A TokenOnly prefix that is not a path |
| [W0401](./W0401) | A name shadowing a context processor variable |
| [W0402](./W0402) | A direct read where a processor variable would do |
| [W0403](./W0403) | A control hidden by a permission its event doesn't check |
| [W0404](./W0404) | A static file linked by hand |
| [W0405](./W0405) | An environment read whose key the compiler can't read |

## Data and the ORM

| Code | |
|---|---|
| [E0501](./E0501) | A Schema field isn't the model's |
| [E0502](./E0502) | A nil Schema attribute |
| [E0503](./E0503) | A Schema field behind a pointer |
| [E0504](./E0504) | A field of a model the query doesn't join |
| [E0505](./E0505) | Values columns that don't fit the struct |
| [E0506](./E0506) | A SQL fragment's template or arguments |
| [E0507](./E0507) | [db] names a dialect the orm doesn't ship |
| [E0508](./E0508) | [db] migrations names no migrations package |
| [W0501](./W0501) | A Count a later join can repeat |
| [W0502](./W0502) | A join read as the model's rows |
| [W0503](./W0503) | A method named like an ORM hook with another signature |
| [W0504](./W0504) | A main imports an orm dialect [db] doesn't declare |

## Frontend and toolchain

| Code | |
|---|---|
| [E0601](./E0601) | The frontend isn't built |
| [E0602](./E0602) | Node.js or the package manager isn't installed |
| [E0603](./E0603) | A frontend dependency is missing |
| [E0604](./E0604) | An asset declaration can't be read |
| [E0605](./E0605) | An asset file isn't there |
| [E0606](./E0606) | Two pages share an asset scope |
| [E0607](./E0607) | vite.config doesn't use the vuka plugin |
| [E0608](./E0608) | TypeScript 7 can't build Vue islands |
| [E0609](./E0609) | The islands have no frontend build to go into |
| [E0610](./E0610) | npm is older than 11 |
| [E0611](./E0611) | vuka.toml doesn't fit its tables |
| [W0601](./W0601) | A component uses a design token no stylesheet defines |
| [W0602](./W0602) | A component drops its caller's attributes or classes |

## Folder routes

| Code | |
|---|---|
| [E0701](./E0701) | Two pages on one path |
| [E0702](./E0702) | Two routes match the same paths |
| [E0703](./E0703) | Something is below a catch-all folder |
| [E0704](./E0704) | A bracketed name names no path parameter |
| [E0705](./E0705) | A path parameter's type can't be in a URL |
| [E0706](./E0706) | A name vuka declares for a page is taken |
| [E0707](./E0707) | A folder route and a hand-written route share a path |
| [E0708](./E0708) | A folder's layout or Guard is malformed |
| [E0709](./E0709) | A method handler doesn't fit |
| [E0710](./E0710) | A folder's Middleware is malformed |
| [E0711](./E0711) | Nothing binds a path parameter |
| [E0712](./E0712) | The fields binding a path parameter disagree on its type |
| [E0713](./E0713) | A parameter is both a file and a folder |
| [E0714](./E0714) | A Params struct makes no parameter folder |
| [E0715](./E0715) | A Layout type wraps no folder |
| [E0716](./E0716) | A Go file the folder's package can't hold |
| [E0717](./E0717) | Two Go files declare one method func |
| [E0718](./E0718) | A file is in the way of pages/route.go |
| [E0719](./E0719) | A page's struct is declared nowhere |
| [E0720](./E0720) | A page declared outside pages/ |
| [E0721](./E0721) | A page whose markup is written in Go |
| [E0722](./E0722) | Two routes on one URL through a route group |
| [E0723](./E0723) | A name in parentheses that names no route group |
| [E0724](./E0724) | The home page outside the root layouts |
| [E0725](./E0725) | A link names no route |
| [E0726](./E0726) | A link gives a route the wrong parameters |
| [E0727](./E0727) | A link gives a query key its page does not keep |
| [E0728](./E0728) | Two page roots serve one route |
| [E0729](./E0729) | A page root whose marker places it nowhere |
| [E0730](./E0730) | A vuka: attribute the language does not lower |
| [W0701](./W0701) | No main package serves the folder routes |
| [W0702](./W0702) | A hand-written folder-route option |
| [W0703](./W0703) | A layout reading the request |
| [W0704](./W0704) | A page's Load that never runs |
| [W0705](./W0705) | A query field urls can't name |
| [W0706](./W0706) | A urls chain vuka fix routes can't name |

## GraphQL

| Code | |
|---|---|
| [E0801](./E0801) | web.GraphQL has nothing to serve |
| [E0802](./E0802) | A Go type the GraphQL schema can't use |
| [E0803](./E0803) | Two declarations take one GraphQL name |
| [E0804](./E0804) | A GraphQL name starting with __ |
| [E0805](./E0805) | A GraphQL declaration that doesn't fit |
| [E0806](./E0806) | A GraphQL subscription |
| [E0807](./E0807) | A GraphQL schema the specification refuses |
| [W0801](./W0801) | A GraphQL field querying once per parent |
| [W0802](./W0802) | A GraphQL list without a limit |
| [W0803](./W0803) | A GraphQL argument's attribute above its function |