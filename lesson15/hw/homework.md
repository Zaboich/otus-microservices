# Решение ДЗ к lesson 15

Сервис пользователей с RESTful CRUD по контракту [User Service 1.0.0](https://app.swaggerhub.com/apis/otus55/users/1.0.0).
Данные хранятся в PostgreSQL, который устанавливается Helm-чартом. Настройки приложения лежат в ConfigMap,
доступы к базе - в Secret, миграции применяет Job. Снаружи сервис доступен через Ingress по адресу
`http://arch.homework/api/v1/user/{userId}`.

Во всех командах контекст кластера задан явно: `--context minikube` у kubectl и `--kube-context minikube` у helm.
Так сделано потому, что текущий контекст в моём kubeconfig указывает на другой кластер. Если текущий контекст
уже minikube, эти флаги можно опустить.

## Состав
* [user-service-chart/](user-service-chart/) | Helm-чарт приложения
* [user-service/](user-service/) - сервис на Go: код, тесты, миграции, Dockerfile, Makefile  
* [user-service/api/openapi.yaml](user-service/api/openapi.yaml) - контракт API с теми кодами ответов, которые возвращает сервис  
* [k8s/](k8s/) - манифесты Kubernetes  
* [postgres/values.yaml](postgres/values.yaml) - values для чарта PostgreSQL 
* [otus-lesson15.postman_collection.json](otus-lesson15.postman_collection.json) - коллекция Postman, базовый URL `http://arch.homework`  
* [newman-run.txt](newman-run.txt) - вывод `newman run` по этой коллекции   

## Сервис

Go 1.27: `net/http` и `database/sql` с драйвером pgx v5. Кроме pgx внешних зависимостей нет.
Сервис слушает порт 8000 и ходит в PostgreSQL через пул соединений.

| Метод и путь                   | Ответ                                                                            |
| ---                            | ---                                                                              |
| `POST /api/v1/user`            | 201, тело - созданный пользователь с `id`, заголовок `Location`                  |
| `GET /api/v1/user/{userId}`    | 200 с пользователем, 404 если его нет                                            |
| `PUT /api/v1/user/{userId}`    | 200 с обновлённым пользователем, 404 если его нет                                |
| `DELETE /api/v1/user/{userId}` | 204, 404 если его нет                                                            |
| `GET /health`                  | 200 `{"status": "OK"}`, liveness проба                                           |
| `GET /ready`                   | 200, если база доступна и таблица `users` существует, иначе 503; readiness проба |

Решения там, где swagger их не задаёт:

* В спецификации у `POST` описан только ответ `default`. Сервис отвечает 201 и возвращает созданного пользователя с присвоенным `id`.
* Все ошибки идут по схеме Error: `{"code": ..., "message": ...}`.
  * 400 - битый JSON, неизвестное поле, невалидное значение поля, нечисловой `userId`;
  * 404 - пользователь не найден;
  * 405 - метод не поддерживается, с заголовком `Allow`;
  * 409 - `username` уже занят, на колонке уникальное ограничение;
  * 500 - внутренняя ошибка, причина остаётся в логе.
* `username` обязателен при создании и не длиннее 256 символов. Остальные поля необязательны, как и в схеме User;
  `email` и `phone` проверяются, если переданы.
* В `PUT` поле `username` можно не передавать, тогда имя пользователя не меняется. В примере `PUT` самой
  спецификации его как раз нет.
* Неизвестное поле в теле - ошибка 400, чтобы опечатка вроде `first_name` не проходила молча.
* Операции списка в спецификации нет, поэтому её нет и в сервисе.

Readiness проверяет не только связь с базой, но и наличие таблицы `users`: пока миграции не применены,
под не получает трафик.

## Образ docker
Multi-stage сборка: `golang:1.27-alpine` -> `alpine:3.24.2`. 
Образ 25.9 МБ, процесс работает от пользователя `app` (uid 10001), файловая система только для чтения.

В образе лежат два бинарника: сам сервис и CLI [golang-migrate](https://github.com/golang-migrate/migrate) v4.20.1,
собранный только с драйвером PostgreSQL. Рядом каталог `migrations` с SQL-файлами. Job миграций запускает
`migrate` из этого же образа, поэтому миграции всегда едут вместе с версией сервиса.

```shell
make -C user-service image
minikube image load zaboich/user-service:amd64
```

`make image` выполняет `docker buildx build --platform linux/amd64 -t zaboich/user-service:amd64 --load .`

Образ в Docker Hub не публиковался: он загружен в minikube напрямую, поэтому в манифестах стоит
`imagePullPolicy: IfNotPresent`. Чтобы проверить через Docker Hub, как в lesson 12, достаточно выполнить
`docker push zaboich/user-service:amd64`: манифесты уже ссылаются на `zaboich/user-service:amd64`.

## Тесты сервиса

```shell
make -C user-service vet
make -C user-service test-integration
```

Go на хосте не установлен, поэтому Makefile запускает утилиты Go в контейнере `golang:1.27-alpine`.
Цель `test-integration` поднимает временный `postgres:17-alpine`, применяет к нему миграции из каталога
`migrations` и прогоняет юнит-тесты API вместе с интеграционными тестами хранилища:

```
?   	user-service/cmd/user-service	[no test files]
ok  	user-service/internal/config	0.004s
ok  	user-service/internal/httpapi	0.028s
ok  	user-service/internal/storage	0.072s
```

## Подготовка стенда

Minikube и контроллер ingress - как в lesson 12:

```shell
minikube start --driver=docker
helm repo add ingress-nginx https://kubernetes.github.io/ingress-nginx/
helm repo update
helm install nginx ingress-nginx/ingress-nginx -n ingress-nginx --create-namespace --set controller.hostPort.enabled=true --set controller.service.type=NodePort
```

В `/etc/hosts` адрес minikube сопоставлен с именем `arch.homework`: `192.168.49.2  arch.homework`.

## Установка базы данных

Пароли чарт берёт из существующего Secret, поэтому namespace, ConfigMap и Secret нужно создать до установки чарта:

```shell
kubectl --context minikube apply -f k8s/00-namespace.yaml -f k8s/10-configmap.yaml -f k8s/10-secret.yaml

helm --kube-context minikube install postgres oci://registry-1.docker.io/bitnamicharts/postgresql --version 18.12.34 -n otus-microservices-15 -f postgres/values.yaml

kubectl --context minikube -n otus-microservices-15 rollout status statefulset/postgres-postgresql --timeout=240s
```

В [postgres/values.yaml](postgres/values.yaml):

* `architecture: standalone` - один экземпляр без репликации;
* `auth.username: app` и `auth.database: users` - пользователь и база для сервиса;
* `auth.existingSecret: user-service-db-credentials` - пароли берутся из Secret, в values их нет;
* `primary.persistence.size: 1Gi` и ресурсы под учебный стенд;
* `image.digest` - у образа `bitnami/postgresql` нет семантических тегов, чарт по умолчанию ставит `latest`.
  Зафиксирован digest образа PostgreSQL 18.7.0, чтобы установка была воспроизводимой.

Получается PostgreSQL 18.7 с сервисом `postgres-postgresql:5432`, пользователь `app`, база `users`.

## Применение первоначальных миграций

```shell
kubectl --context minikube apply -f k8s/20-migrate-job.yaml
kubectl --context minikube -n otus-microservices-15 wait --for=condition=complete job/user-service-migrate --timeout=180s
kubectl --context minikube -n otus-microservices-15 logs job/user-service-migrate
```

```
job.batch/user-service-migrate condition met
2026/12/15 12:14:24 Start buffering 1/u create_users
2026/12/15 12:14:24 Read and execute 1/u create_users
2026/12/15 12:14:24 Finished 1/u create_users (read 2.129637ms, ran 4.438455ms)
2026/12/15 12:14:24 Finished after 8.011398ms
2026/12/15 12:14:24 Closing source and database
```

Миграция `000001_create_users` создаёт таблицу `users`. `migrate` ведёт учёт версий в таблице
`schema_migrations`, поэтому повторный запуск безопасен: в логе будет `no change`.
Законченный Job повторно не выполняется, так что для нового запуска его нужно сначала удалить:
`kubectl --context minikube -n otus-microservices-15 delete job user-service-migrate`.

## Запуск приложения

Одна команда применяет манифесты в нужном порядке. Порядок задают числовые префиксы имён файлов,
kubectl обходит каталог по алфавиту:

```shell
kubectl --context minikube apply -f k8s/
kubectl --context minikube -n otus-microservices-15 rollout status deployment/user-service-deployment --timeout=120s
```

```
namespace/otus-microservices-15 unchanged
configmap/user-service-config unchanged
secret/user-service-db-credentials configured
job.batch/user-service-migrate created
deployment.apps/user-service-deployment created
ingress.networking.k8s/user-service-ingress created
service/user-service-svc created
deployment "user-service-deployment" successfully rolled out
```

Job миграций и Deployment создаются одной командой и стартуют параллельно. Это безопасно: readiness
возвращает 503, пока таблицы `users` нет, и трафик идёт только к подам, для которых миграции уже применены.

## Подготовлены манифесты

* [00-namespace.yaml](k8s/00-namespace.yaml) - namespace `otus-microservices-15`.
* [10-configmap.yaml](k8s/10-configmap.yaml) - ConfigMap `user-service-config`: порт, уровень логирования,
  адрес базы данных, имя базы и имя пользователя. Подключается к Deployment через `envFrom`.
* [10-secret.yaml](k8s/10-secret.yaml) - Secret `user-service-db-credentials` с ключами `postgres-password`
  и `password`. Его используют чарт PostgreSQL, Deployment и Job миграций. Значения учебные и годятся
  только для локального minikube: в реальном окружении Secret с паролями в git не хранят, для этого есть
  External Secrets, Sealed Secrets или SOPS.
* [20-migrate-job.yaml](k8s/20-migrate-job.yaml) - Job `user-service-migrate`: запускает `migrate up` из образа
  сервиса. Пароль передаётся переменной окружения `PGPASSWORD` и не попадает в строку запуска процесса.
* [30-deployment.yaml](k8s/30-deployment.yaml) - Deployment `user-service-deployment`: 2 реплики, liveness `/health`,
  readiness `/ready`, requests и limits, запуск не от root с файловой системой только для чтения.
* [30-service.yaml](k8s/30-service.yaml) - ClusterIP `user-service-svc`, порт 80 -> 8000.
* [30-ingress.yaml](k8s/30-ingress.yaml) - Ingress `user-service-ingress` с host `arch.homework` и путём `/api/v1`.
  Rewrite не нужен: сервис сам обслуживает этот префикс.

Правило `/` из lesson 12 остаётся в namespace `otus-microservices-12`. Путь `/api/v1` конкретнее и с ним
не пересекается, оба сервиса работают на одном хосте.

## Тестирование

Несколько запросов curl через Ingress:

```shell
curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"username":"johndoe589","firstName":"John","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71002003040"}' \
  http://arch.homework/api/v1/user
curl -i http://arch.homework/api/v1/user/1
curl -i -X PUT -H 'Content-Type: application/json' \
  -d '{"firstName":"Julie","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71004242424"}' \
  http://arch.homework/api/v1/user/1
curl -i -X DELETE http://arch.homework/api/v1/user/1
curl -i http://arch.homework/api/v1/user/1
```

```
HTTP/1.1 201 Created
Location: /api/v1/user/1
{"id":1,"username":"johndoe589","firstName":"John","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71002003040"}

HTTP/1.1 200 OK
{"id":1,"username":"johndoe589","firstName":"John","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71002003040"}

HTTP/1.1 200 OK
{"id":1,"username":"johndoe589","firstName":"Julie","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71004242424"}

HTTP/1.1 204 No Content

HTTP/1.1 404 Not Found
{"code":404,"message":"user not found"}
```

Коллекция Postman: [otus-lesson15.postman_collection.json](otus-lesson15.postman_collection.json).
Переменная `baseUrl` равна `http://arch.homework`. Коллекция проходит сценарий создание -> получение ->
изменение -> получение -> удаление -> получение (404) и проверяет ошибки: повторный `username`, невалидный
`email`, битый JSON, нечисловой `userId`, неизвестный путь. Запуск:

```shell
docker run --rm --network host -v "$PWD":/etc/newman:Z docker.io/postman/newman:6-alpine run otus-lesson15.postman_collection.json
```

Полный вывод - в [newman-run.txt](newman-run.txt), итог:

```
│              iterations │                1 │               0 │
│                requests │               13 │               0 │
│            test-scripts │               11 │               0 │
│      prerequest-scripts │                1 │               0 │
│              assertions │               24 │               0 │
```

Коллекция lesson 12 на том же хосте после установки этого ДЗ тоже проходит: `GET /health`,
`GET /otusapp/test/health` и оба 404 отвечают как раньше.

## Задание со звёздочкой: Helm-чарт приложения

[user-service-chart/](user-service-chart/) шаблонизирует те же объекты, что и каталог `k8s/`:

```
user-service-chart/
  Chart.yaml
  values.yaml
  templates/
    _helpers.tpl
    configmap.yaml
    deployment.yaml
    ingress.yaml
    migrate-job.yaml
    NOTES.txt
    service.yaml
    tests/
      test-connection.yaml
```

Что параметризовано в `values.yaml`: число реплик, образ и политика его загрузки, порт Service, класс, host и
путь Ingress, настройки приложения (порт, логирование, адрес базы), имя Secret с паролем, ресурсы,
включение миграций.

Отличия от манифестов, которые даёт именно Helm:

* Job миграций - хук `pre-install,pre-upgrade`. Helm ждёт его завершения и удаляет после успеха,
  поэтому при каждом обновлении Job создаётся заново, и иммутабельность шаблона Job не мешает.
* В Deployment добавлена аннотация `checksum/config` с суммой ConfigMap: при изменении настроек поды
  пересоздаются сами.
* Secret чарт не создаёт, а ссылается на существующий, как и чарт PostgreSQL.
* `helm test` запускает под из образа сервиса и проверяет `/ready` через Service.

Чарт и каталог `k8s/` - два способа поставить одно и то же: у них общий путь `/api/v1` на `arch.homework`,
и ingress-nginx не даёт объявить его дважды. Поэтому перед установкой чарта приложение из манифестов
удаляется, а база и Secret остаются.

```shell
helm lint user-service-chart
helm template user-service user-service-chart -n otus-microservices-15

kubectl --context minikube delete -f k8s/10-configmap.yaml -f k8s/20-migrate-job.yaml \
  -f k8s/30-deployment.yaml -f k8s/30-service.yaml -f k8s/30-ingress.yaml

helm --kube-context minikube install user-service user-service-chart -n otus-microservices-15
helm --kube-context minikube -n otus-microservices-15 test user-service
```

Изменение значений и откат:

```shell
helm --kube-context minikube -n otus-microservices-15 upgrade user-service user-service-chart \
  --set replicaCount=3 --set config.logLevel=debug
helm --kube-context minikube -n otus-microservices-15 history user-service
helm --kube-context minikube -n otus-microservices-15 rollback user-service 1
```

После `upgrade` в кластере 3 реплики, поды пересозданы, потому что изменилась сумма ConfigMap, а хук миграций
отработал снова. После `rollback` снова 2 реплики:

```
REVISION  STATUS      CHART              APP VERSION  DESCRIPTION
1         superseded  user-service-0.1.0  1.0.0      Install complete
2         superseded  user-service-0.1.0  1.0.0      Upgrade complete
3         deployed    user-service-0.1.0  1.0.0      Rollback to 1
```

С чартом коллекция Postman проходит с тем же результатом: 13 запросов, 24 проверки, 0 провалов.

Возврат к манифестам:

```shell
helm --kube-context minikube uninstall user-service -n otus-microservices-15
kubectl --context minikube apply -f k8s/
```

## Удаление

Удалить всё, включая базу данных и её данные: вместе с namespace удаляется PVC.

```shell
helm --kube-context minikube uninstall postgres -n otus-microservices-15
kubectl --context minikube delete -f k8s/
```

Удалить только приложение, оставив базу данных:

```shell
kubectl --context minikube delete -f k8s/20-migrate-job.yaml -f k8s/30-deployment.yaml -f k8s/30-service.yaml -f k8s/30-ingress.yaml
```
