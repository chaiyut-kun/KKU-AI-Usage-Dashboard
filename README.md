# KKU AI API proxy and Usage dashboard TUI-Based
dashboard สำหรับ ดู usage ของ AI แต่ละโมเดลว่าเหลือเหล่าไหร่, ใช้ไปเท่าไหร่และยังเหลือให้ใช้อีกเท่าไหร่

# [ Remark ]
โปรเจ็คนี้มีการใช้ LLM ในการช่วยออกแบบโครงสร้างและการเขียนโค้ดโปรแกรมหลายส่วนๆ
(เนื่องจากเป็นโปรเจ็คที่ทำขึ้นเพราะความต้องการทดลองเท่านั้น) โปรดใช้งานอย่างระมัดระวัง

# Installation
- required go version >=1.25 

## manual install 
- git clone
```bash
git clone 
```

- install dependency
```bash
go mod tidy
```

- build app
```bash
go build -o <your app name (such as kku-usage)>
```

- run program
```bash
./<your app name>

# example
./kku-usage
```

- [optional] Move builded program to go bin path
```bash
# example
mv ./kku-usage $(go env GOPATH)/bin
```