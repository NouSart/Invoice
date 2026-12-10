<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import PageHeader from '@/components/PageHeader.vue'

const router = useRouter()
const formRef = ref<FormInstance>()

/**
 * 表单骨架：字段与 supplement-v1.4 / B3-T3 对齐。
 * TODO(F2-T2): 校验规则以 B3-T3 为准（金额两位小数、日期合法、code ≤32、
 * seller/buyer ≤200、tip ≤500）；提交接 POST /api/records（B3-T2）。
 * TODO(C0-T1): 金额/日期/类型改为生成类型，禁止在此重复定义枚举。
 */
const form = reactive({
  code: '',
  amount: undefined as number | undefined,
  date: '',
  seller: '',
  buyer: '',
  amoType: 0 as 0 | 1,
  tip: '',
})

const rules: FormRules<typeof form> = {
  amount: [{ required: true, message: '请输入金额', trigger: 'blur' }],
  date: [{ required: true, message: '请选择日期', trigger: 'change' }],
}

async function handleSubmit(): Promise<void> {
  const valid = await formRef.value?.validate().catch(() => false)
  if (!valid) return
  // TODO(B3-T2): 接 POST /api/records。
  ElMessage.warning('新建接口未接入（等待 B3-T2）')
}

function handleCancel(): void {
  void router.back()
}
</script>

<template>
  <div class="page">
    <PageHeader title="新建报销" description="金额与日期为必填；发票号码由系统生成" />

    <el-card shadow="never">
      <el-form ref="formRef" :model="form" :rules="rules" label-width="96px" class="form">
        <el-form-item label="发票号码">
          <el-input model-value="保存后由系统生成" disabled />
        </el-form-item>
        <el-form-item label="票面代码" prop="code">
          <el-input v-model="form.code" maxlength="32" show-word-limit placeholder="可空、可重复" />
        </el-form-item>
        <el-form-item label="金额" prop="amount">
          <el-input-number
            v-model="form.amount"
            :precision="2"
            :min="0.01"
            :step="1"
            controls-position="right"
            class="form__amount"
          />
        </el-form-item>
        <el-form-item label="开票日期" prop="date">
          <el-date-picker v-model="form.date" type="date" value-format="YYYY-MM-DD" placeholder="选择日期" />
        </el-form-item>
        <el-form-item label="费用类型">
          <el-radio-group v-model="form.amoType">
            <el-radio :value="0">非实物类</el-radio>
            <el-radio :value="1">实物类</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="销售方">
          <el-input v-model="form.seller" maxlength="200" placeholder="选填" />
        </el-form-item>
        <el-form-item label="购买方">
          <el-input v-model="form.buyer" maxlength="200" placeholder="选填" />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="form.tip" type="textarea" maxlength="500" show-word-limit :rows="3" />
        </el-form-item>

        <el-form-item>
          <el-button type="primary" @click="handleSubmit">保存</el-button>
          <el-button @click="handleCancel">取消</el-button>
        </el-form-item>
      </el-form>
    </el-card>
  </div>
</template>

<style scoped>
.form {
  max-width: 640px;
}

.form__amount {
  width: 100%;
}
</style>
